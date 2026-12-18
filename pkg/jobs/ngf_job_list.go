/**

Copyright 2024 F5, Inc.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.

**/

package jobs

import (
	"context"
	"encoding/json"
	"github.com/nginxinc/nginx-k8s-supportpkg/pkg/crds"
	"github.com/nginxinc/nginx-k8s-supportpkg/pkg/data_collector"
	"github.com/nginxinc/nginx-k8s-supportpkg/pkg/redact"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"path/filepath"
	"strings"
	"time"
)

const (
	ngfControlPlaneContainer = "nginx-gateway"
	ngfDataPlaneContainer    = "nginx"
	ngfGatewayNameLabel      = "gateway.networking.k8s.io/gateway-name"
)

func findContainer(pod *corev1.Pod, name string) *corev1.Container {
	for i := range pod.Spec.Containers {
		if pod.Spec.Containers[i].Name == name {
			return &pod.Spec.Containers[i]
		}
	}
	return nil
}

// hasWorkloadOwner reports whether the pod is controlled by a workload controller. NGF always provisions data plane
// pods through a Deployment or DaemonSet, so bare pods that merely copy NGF's labels are not exec'd into.
func hasWorkloadOwner(pod *corev1.Pod) bool {
	for _, owner := range pod.OwnerReferences {
		if owner.Controller != nil && *owner.Controller {
			switch owner.Kind {
			case "ReplicaSet", "Deployment", "DaemonSet", "StatefulSet":
				return true
			}
		}
	}
	return false
}

// isNGFDataPlanePod reports whether the pod runs NGINX for NGF. Provisioned data plane pods carry the
// Gateway name as a label (or as an annotation when the name is too long for a label). Older NGF
// versions run the nginx container in the same pod as the controller. Labels and containers are set by whoever
// creates the pod, so this selection is a convenience, not a trust boundary: output from a namespace you do not
// control should be treated as untrusted.
func isNGFDataPlanePod(pod *corev1.Pod) bool {
	if findContainer(pod, ngfDataPlaneContainer) == nil || !hasWorkloadOwner(pod) {
		return false
	}
	if _, ok := pod.Labels[ngfGatewayNameLabel]; ok {
		return true
	}
	if _, ok := pod.Annotations[ngfGatewayNameLabel]; ok {
		return true
	}
	return findContainer(pod, ngfControlPlaneContainer) != nil
}

// imageTag returns the tag of a container image reference, or "" if the reference has no tag.
func imageTag(image string) string {
	if i := strings.Index(image, "@"); i >= 0 {
		image = image[:i]
	}
	i := strings.LastIndex(image, ":")
	if i < 0 || strings.Contains(image[i+1:], "/") {
		return ""
	}
	return image[i+1:]
}

// ngfPlusAPIScript queries the NGINX Plus API over the unix socket NGF configures, so it does not depend on
// the allowed-address list of the TCP listener. It prints a note instead when the API is not available (NGINX OSS).
// Keyval zones are deliberately not collected: they hold runtime data that can include tokens and client details.
const ngfPlusAPIScript = `S=/var/run/nginx/nginx-plus-api.sock
if [ ! -S "$S" ]; then echo "NGINX Plus API not available"; exit 0; fi
if ! command -v curl >/dev/null 2>&1; then echo "curl not available in the container"; exit 0; fi
V=$(curl -s --max-time 3 --unix-socket "$S" http://localhost/api/ | tr -d '[] ' | awk -F, '{print $NF}')
if [ -z "$V" ]; then echo "NGINX Plus API did not return a version"; exit 0; fi
echo "API_VERSION: $V"
for p in nginx processes connections slabs http/requests http/server_zones http/location_zones http/caches http/upstreams; do
  echo "**** /api/$V/$p ****"
  curl -s --max-time 3 --unix-socket "$S" "http://localhost/api/$V/$p"
  echo
done`

type ngfContainerState struct {
	Name         string                `json:"name"`
	Ready        bool                  `json:"ready"`
	RestartCount int32                 `json:"restartCount"`
	State        corev1.ContainerState `json:"state"`
	LastState    corev1.ContainerState `json:"lastState"`
}

type ngfPodState struct {
	Name           string                `json:"name"`
	Namespace      string                `json:"namespace"`
	Role           string                `json:"role"`
	Node           string                `json:"node,omitempty"`
	Phase          corev1.PodPhase       `json:"phase"`
	Reason         string                `json:"reason,omitempty"`
	Message        string                `json:"message,omitempty"`
	Conditions     []corev1.PodCondition `json:"conditions,omitempty"`
	Containers     []ngfContainerState   `json:"containers,omitempty"`
	InitContainers []ngfContainerState   `json:"initContainers,omitempty"`
}

func containerStates(statuses []corev1.ContainerStatus) []ngfContainerState {
	states := make([]ngfContainerState, 0, len(statuses))
	for _, status := range statuses {
		states = append(states, ngfContainerState{
			Name:         status.Name,
			Ready:        status.Ready,
			RestartCount: status.RestartCount,
			State:        status.State,
			LastState:    status.LastTerminationState,
		})
	}
	return states
}

// forEachPod calls fn for every pod in the collected namespaces, logging namespaces whose pods cannot be listed.
func forEachPod(dc *data_collector.DataCollector, ctx context.Context, fn func(namespace string, pod *corev1.Pod)) {
	for _, namespace := range dc.Namespaces {
		pods, err := dc.K8sCoreClientSet.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{})
		if err != nil {
			dc.Logger.Printf("\tCould not retrieve pod list for namespace %s: %v\n", namespace, err)
			continue
		}
		for i := range pods.Items {
			fn(namespace, &pods.Items[i])
		}
	}
}

// execInPod runs command in a container, recording and logging any failure in result.
func execInPod(dc *data_collector.DataCollector, ctx context.Context, result *JobResult, namespace, pod, container string, command []string) ([]byte, bool) {
	res, err := dc.PodExecutor(namespace, pod, container, command, ctx)
	if err != nil {
		result.Error = err
		dc.Logger.Printf("\tCommand execution %s failed for pod %s in namespace %s: %v\n", command, pod, namespace, err)
		return nil, false
	}
	return res, true
}

func execFilePath(dc *data_collector.DataCollector, namespace, pod, fileSuffix string) string {
	return filepath.Join(dc.BaseDir, "exec", namespace, pod+"__"+fileSuffix)
}

// ngfDataPlaneExecJob builds a job that runs command in the nginx container of every NGF data plane pod and
// stores the output in <pod>__<fileSuffix>. The job is skipped when excluded reports true; excluded may be nil.
func ngfDataPlaneExecJob(name string, timeout time.Duration, excluded func(*data_collector.DataCollector) bool, command []string, fileSuffix string) Job {
	return Job{
		Name:    name,
		Timeout: timeout,
		Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
			if excluded != nil && excluded(dc) {
				dc.Logger.Printf("\tSkipping %s as it is excluded by a command line flag\n", name)
				ch <- JobResult{Skipped: true}
				return
			}
			jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
			forEachPod(dc, ctx, func(namespace string, pod *corev1.Pod) {
				if !isNGFDataPlanePod(pod) {
					return
				}
				if pod.Status.Phase != corev1.PodRunning {
					dc.Logger.Printf("\tSkipping %s for pod %s in namespace %s: pod is %s\n", name, pod.Name, namespace, pod.Status.Phase)
					return
				}
				if res, ok := execInPod(dc, ctx, &jobResult, namespace, pod.Name, ngfDataPlaneContainer, command); ok {
					jobResult.Files[execFilePath(dc, namespace, pod.Name, fileSuffix)] = redact.Text(res)
				}
			})
			ch <- jobResult
		},
	}
}

// queryCRD queries a CRD at its preferred version and, if the cluster does not serve it, at its fallback version.
// served caches the version that worked for each resource.
func queryCRD(dc *data_collector.DataCollector, ctx context.Context, crd crds.Crd, namespace string, served map[string]string) ([]byte, error) {
	key := crd.Resource + "." + crd.Group
	if version, ok := served[key]; ok {
		crd.Version, crd.FallbackVersion = version, ""
	}
	result, err := dc.QueryCRD(crd, namespace, ctx)
	if err != nil && crd.FallbackVersion != "" && apierrors.IsNotFound(err) {
		dc.Debugf("%s.%s/%s is not served, trying %s", crd.Resource, crd.Group, crd.Version, crd.FallbackVersion)
		crd.Version, crd.FallbackVersion = crd.FallbackVersion, ""
		result, err = dc.QueryCRD(crd, namespace, ctx)
	}
	if err == nil {
		served[key] = crd.Version
	}
	return result, err
}

func NGFJobList() []Job {
	jobList := []Job{
		{
			Name:    "exec-nginx-gateway-version",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				command := []string{"/usr/bin/gateway", "--help"}
				forEachPod(dc, ctx, func(namespace string, pod *corev1.Pod) {
					container := findContainer(pod, ngfControlPlaneContainer)
					if container == nil {
						return
					}
					file := execFilePath(dc, namespace, pod.Name, "nginx-gateway-version.txt")
					if tag := imageTag(container.Image); tag != "" {
						jobResult.Files[file] = []byte("image: " + container.Image + "\nversion: " + tag + "\n")
						return
					}
					// Digest-pinned or untagged image: fall back to the binary's output, only in pods owned by a workload.
					if !hasWorkloadOwner(pod) {
						dc.Logger.Printf("\tSkipping exec in pod %s in namespace %s: pod has no workload owner\n", pod.Name, namespace)
						return
					}
					if res, ok := execInPod(dc, ctx, &jobResult, namespace, pod.Name, ngfControlPlaneContainer, command); ok {
						jobResult.Files[file] = append([]byte("image: "+container.Image+"\n"), res...)
					}
				})
				ch <- jobResult
			},
		},
		ngfDataPlaneExecJob("exec-nginx-t", time.Second*10, nil, []string{"/usr/sbin/nginx", "-T"}, "nginx-t.txt"),
		{
			Name:    "crd-objects",
			Timeout: time.Second * 30,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				// served remembers which version of a CRD the cluster answered to, so a fallback is not retried per namespace.
				served := map[string]string{}
				collect := func(crd crds.Crd, namespace, dir string) {
					result, err := queryCRD(dc, ctx, crd, namespace, served)
					if err != nil {
						dc.Logger.Printf("\tCRD %s.%s/%s could not be collected in namespace %s: %v\n", crd.Resource, crd.Group, crd.Version, namespace, err)
						return
					}
					// Snippets and filters can contain inline credentials, so every string value is redacted.
					jobResult.Files[filepath.Join(dc.BaseDir, "crds", dir, crd.Resource+".json")] = redact.JSON(result)
				}
				for _, crd := range crds.GetNGFCRDList() {
					if crd.ClusterScoped {
						collect(crd, "", "cluster")
						continue
					}
					for _, namespace := range dc.Namespaces {
						collect(crd, namespace, namespace)
					}
				}
				ch <- jobResult
			},
		},
		{
			Name:    "ngf-pod-state",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				forEachPod(dc, ctx, func(namespace string, pod *corev1.Pod) {
					role := "data-plane"
					if findContainer(pod, ngfControlPlaneContainer) != nil {
						role = "control-plane"
					} else if !isNGFDataPlanePod(pod) {
						return
					}
					state, err := json.Marshal(ngfPodState{
						Name:           pod.Name,
						Namespace:      namespace,
						Role:           role,
						Node:           pod.Spec.NodeName,
						Phase:          pod.Status.Phase,
						Reason:         pod.Status.Reason,
						Message:        pod.Status.Message,
						Conditions:     pod.Status.Conditions,
						Containers:     containerStates(pod.Status.ContainerStatuses),
						InitContainers: containerStates(pod.Status.InitContainerStatuses),
					})
					if err != nil {
						dc.Logger.Printf("\tCould not marshal state of pod %s in namespace %s: %v\n", pod.Name, namespace, err)
						return
					}
					// Termination messages are free text written by the application.
					jobResult.Files[filepath.Join(dc.BaseDir, "pod-state", namespace, pod.Name+".json")] = redact.JSON(state)
				})
				ch <- jobResult
			},
		},
		ngfDataPlaneExecJob("exec-nginx-v", time.Second*10, nil, []string{"/usr/sbin/nginx", "-V"}, "nginx-V.txt"),
		// Only the config file is read; the secrets directory next to it is never touched.
		ngfDataPlaneExecJob("exec-agent-config", time.Second*10,
			func(dc *data_collector.DataCollector) bool { return dc.ExcludeAgentConfigs },
			[]string{"cat", "/etc/nginx-agent/nginx-agent.conf"}, "nginx-agent.conf.txt"),
		ngfDataPlaneExecJob("exec-api-stats", time.Second*30,
			func(dc *data_collector.DataCollector) bool { return dc.ExcludeAPIStats },
			[]string{"sh", "-c", ngfPlusAPIScript}, "api-stats.txt"),
	}
	return jobList
}

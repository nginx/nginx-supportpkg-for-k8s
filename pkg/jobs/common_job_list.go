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
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/nginxinc/nginx-k8s-supportpkg/pkg/data_collector"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// restartedContainers returns the names of the containers of a pod that have restarted at least once.
func restartedContainers(pod *corev1.Pod) map[string]bool {
	restarted := make(map[string]bool)
	for _, status := range pod.Status.ContainerStatuses {
		if status.RestartCount > 0 {
			restarted[status.Name] = true
		}
	}
	return restarted
}

// collectContainerLog stores the current (or previous, after a restart) log of a container in result, applying the
// --tail and --since limits. A missing previous log is not an error: Kubernetes only keeps it for the last restart.
func collectContainerLog(dc *data_collector.DataCollector, result *JobResult, namespace, pod, container string, previous bool) {
	suffix := ".txt"
	if previous {
		suffix = ".previous.txt"
	}
	options := &corev1.PodLogOptions{Container: container, Previous: previous}
	if dc.LogTailLines > 0 {
		options.TailLines = &dc.LogTailLines
	}
	if dc.LogSince > 0 {
		// The API rejects 0, so a positive sub-second duration is rounded up to one second.
		sinceSeconds := max(int64(dc.LogSince.Seconds()), 1)
		options.SinceSeconds = &sinceSeconds
	}
	dc.Debugf("Collecting logs for %s/%s container %s (previous=%t)", namespace, pod, container, previous)

	podLogs, err := dc.K8sCoreClientSet.CoreV1().Pods(namespace).GetLogs(pod, options).Stream(context.TODO())
	if err != nil {
		dc.Logger.Printf("\tCould not get logs for pod %s/%s: %v\n", namespace, pod, err)
		return
	}
	buf := new(bytes.Buffer)
	if _, err := io.Copy(buf, podLogs); err != nil {
		result.Error = err
		dc.Logger.Printf("\tCould not copy log buffer for pod %s/%s: %v\n", namespace, pod, err)
	} else {
		result.Files[filepath.Join(dc.BaseDir, "logs", namespace, fmt.Sprintf("%s__%s%s", pod, container, suffix))] = buf.Bytes()
	}
	if err := podLogs.Close(); err != nil {
		result.Error = err
		dc.Logger.Printf("\tCould not close logs for pod %s/%s: %v\n", namespace, pod, err)
	}
}

func CommonJobList() []Job {
	jobList := []Job{
		{
			Name:    "pod-list",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				for _, namespace := range dc.Namespaces {
					result, err := dc.K8sCoreClientSet.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{})
					if err != nil {
						dc.Logger.Printf("\tCould not retrieve pod list for namespace %s: %v\n", namespace, err)
					} else {
						jsonResult, _ := json.MarshalIndent(result, "", "  ")
						jobResult.Files[filepath.Join(dc.BaseDir, "resources", namespace, "pods.json")] = jsonResult
					}
				}
				ch <- jobResult
			},
		},
		{
			Name:    "collect-pods-logs",
			Timeout: time.Second * 120,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				for _, namespace := range dc.Namespaces {
					pods, err := dc.K8sCoreClientSet.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{})
					if err != nil {
						dc.Logger.Printf("\tCould not retrieve pod list for namespace %s: %v\n", namespace, err)
					}
					for _, pod := range pods.Items {
						restarted := restartedContainers(&pod)
						for _, container := range pod.Spec.Containers {
							collectContainerLog(dc, &jobResult, namespace, pod.Name, container.Name, false)
							if restarted[container.Name] {
								collectContainerLog(dc, &jobResult, namespace, pod.Name, container.Name, true)
							}
						}
					}
				}
				ch <- jobResult
			},
		},
		{
			Name:    "pv-list",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				for _, namespace := range dc.Namespaces {
					result, err := dc.K8sCoreClientSet.CoreV1().PersistentVolumes().List(ctx, metav1.ListOptions{})
					if err != nil {
						dc.Logger.Printf("\tCould not retrieve persistent volumes list %s: %v\n", namespace, err)
					} else {
						jsonResult, _ := json.MarshalIndent(result, "", "  ")
						jobResult.Files[filepath.Join(dc.BaseDir, "resources", namespace, "persistentvolumes.json")] = jsonResult
					}
				}
				ch <- jobResult
			},
		},
		{
			Name:    "pvc-list",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				for _, namespace := range dc.Namespaces {
					result, err := dc.K8sCoreClientSet.CoreV1().PersistentVolumeClaims(namespace).List(ctx, metav1.ListOptions{})
					if err != nil {
						dc.Logger.Printf("\tCould not retrieve persistent volume claims list %s: %v\n", namespace, err)
					} else {
						jsonResult, _ := json.MarshalIndent(result, "", "  ")
						jobResult.Files[filepath.Join(dc.BaseDir, "resources", namespace, "persistentvolumeclaims.json")] = jsonResult
					}
				}
				ch <- jobResult
			},
		},
		{
			Name:    "sc-list",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				for _, namespace := range dc.Namespaces {
					result, err := dc.K8sCoreClientSet.StorageV1().StorageClasses().List(ctx, metav1.ListOptions{})
					if err != nil {
						dc.Logger.Printf("\tCould not retrieve storage classes list %s: %v\n", namespace, err)
					} else {
						jsonResult, _ := json.MarshalIndent(result, "", "  ")
						jobResult.Files[filepath.Join(dc.BaseDir, "resources", namespace, "storageclasses.json")] = jsonResult
					}
				}
				ch <- jobResult
			},
		},
		{
			Name:    "apiresources-list",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				for _, namespace := range dc.Namespaces {
					discoveryClient, ok := dc.K8sCoreClientSet.Discovery().(interface {
						ServerPreferredResources() ([]*metav1.APIResourceList, error)
					})
					if !ok {
						dc.Logger.Printf("\tDiscovery() does not implement ServerPreferredResources for namespace %s\n", namespace)
						continue
					}
					result, err := discoveryClient.ServerPreferredResources()
					if err != nil {
						dc.Logger.Printf("\tCould not retrieve API resources list %s: %v\n", namespace, err)
					} else {
						jsonResult, _ := json.MarshalIndent(result, "", "  ")
						jobResult.Files[filepath.Join(dc.BaseDir, "resources", namespace, "apiresources.json")] = jsonResult
					}
				}
				ch <- jobResult
			},
		},
		{
			Name:    "apiversions-list",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				for _, namespace := range dc.Namespaces {
					result, err := dc.K8sCoreClientSet.Discovery().ServerGroups()
					if err != nil {
						dc.Logger.Printf("\tCould not retrieve API versions list %s: %v\n", namespace, err)
					} else {
						jsonResult, _ := json.MarshalIndent(result, "", "  ")
						jobResult.Files[filepath.Join(dc.BaseDir, "resources", namespace, "apiversions.json")] = jsonResult
					}
				}
				ch <- jobResult
			},
		},
		{
			Name:    "events-list",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				for _, namespace := range dc.Namespaces {
					result, err := dc.K8sCoreClientSet.CoreV1().Events(namespace).List(ctx, metav1.ListOptions{})
					if err != nil {
						dc.Logger.Printf("\tCould not retrieve events list for namespace %s: %v\n", namespace, err)
					} else {
						jsonResult, _ := json.MarshalIndent(result, "", "  ")
						jobResult.Files[filepath.Join(dc.BaseDir, "resources", namespace, "events.json")] = jsonResult
					}
				}
				ch <- jobResult
			},
		},
		{
			Name:    "configmap-list",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				for _, namespace := range dc.Namespaces {
					result, err := dc.K8sCoreClientSet.CoreV1().ConfigMaps(namespace).List(ctx, metav1.ListOptions{})
					if err != nil {
						dc.Logger.Printf("\tCould not retrieve configmap list for namespace %s: %v\n", namespace, err)
					} else {
						jsonResult, _ := json.MarshalIndent(result, "", "  ")
						jobResult.Files[filepath.Join(dc.BaseDir, "resources", namespace, "configmaps.json")] = jsonResult
					}
				}

				ch <- jobResult
			},
		},
		{
			Name:    "service-list",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				for _, namespace := range dc.Namespaces {
					result, err := dc.K8sCoreClientSet.CoreV1().Services(namespace).List(ctx, metav1.ListOptions{})
					if err != nil {
						dc.Logger.Printf("\tCould not retrieve services list for namespace %s: %v\n", namespace, err)
					} else {
						jsonResult, _ := json.MarshalIndent(result, "", "  ")
						jobResult.Files[filepath.Join(dc.BaseDir, "resources", namespace, "services.json")] = jsonResult
					}
				}
				ch <- jobResult
			},
		},
		{
			Name:    "deployment-list",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				for _, namespace := range dc.Namespaces {
					result, err := dc.K8sCoreClientSet.AppsV1().Deployments(namespace).List(ctx, metav1.ListOptions{})
					if err != nil {
						dc.Logger.Printf("\tCould not retrieve deployments list for namespace %s: %v\n", namespace, err)
					} else {
						jsonResult, _ := json.MarshalIndent(result, "", "  ")
						jobResult.Files[filepath.Join(dc.BaseDir, "resources", namespace, "deployments.json")] = jsonResult
					}
				}
				ch <- jobResult
			},
		},
		{
			Name:    "statefulset-list",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				for _, namespace := range dc.Namespaces {
					result, err := dc.K8sCoreClientSet.AppsV1().StatefulSets(namespace).List(ctx, metav1.ListOptions{})
					if err != nil {
						dc.Logger.Printf("\tCould not retrieve statefulsets list for namespace %s: %v\n", namespace, err)
					} else {
						jsonResult, _ := json.MarshalIndent(result, "", "  ")
						jobResult.Files[filepath.Join(dc.BaseDir, "resources", namespace, "statefulsets.json")] = jsonResult
					}
				}
				ch <- jobResult
			},
		},
		{
			Name:    "daemonsets-list",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				for _, namespace := range dc.Namespaces {
					result, err := dc.K8sCoreClientSet.AppsV1().DaemonSets(namespace).List(ctx, metav1.ListOptions{})
					if err != nil {
						dc.Logger.Printf("\tCould not retrieve daemonsets list for namespace %s: %v\n", namespace, err)
					} else {
						jsonResult, _ := json.MarshalIndent(result, "", "  ")
						jobResult.Files[filepath.Join(dc.BaseDir, "resources", namespace, "daemonsets.json")] = jsonResult
					}
				}
				ch <- jobResult
			},
		},
		{
			Name:    "replicaset-list",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				for _, namespace := range dc.Namespaces {
					result, err := dc.K8sCoreClientSet.AppsV1().ReplicaSets(namespace).List(ctx, metav1.ListOptions{})
					if err != nil {
						dc.Logger.Printf("\tCould not retrieve replicasets list for namespace %s: %v\n", namespace, err)
					} else {
						jsonResult, _ := json.MarshalIndent(result, "", "  ")
						jobResult.Files[filepath.Join(dc.BaseDir, "resources", namespace, "replicasets.json")] = jsonResult
					}
				}
				ch <- jobResult
			},
		},
		{
			Name:    "lease-list",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				for _, namespace := range dc.Namespaces {
					result, err := dc.K8sCoreClientSet.CoordinationV1().Leases(namespace).List(ctx, metav1.ListOptions{})
					if err != nil {
						dc.Logger.Printf("\tCould not retrieve leases list for namespace %s: %v\n", namespace, err)
					} else {
						jsonResult, _ := json.MarshalIndent(result, "", "  ")
						jobResult.Files[filepath.Join(dc.BaseDir, "resources", namespace, "leases.json")] = jsonResult
					}
				}
				ch <- jobResult
			},
		},
		{
			Name:    "roles-list",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				for _, namespace := range dc.Namespaces {
					result, err := dc.K8sCoreClientSet.RbacV1().Roles(namespace).List(ctx, metav1.ListOptions{})
					if err != nil {
						dc.Logger.Printf("\tCould not retrieve roles list for namespace %s: %v\n", namespace, err)
					} else {
						jsonResult, _ := json.MarshalIndent(result, "", "  ")
						jobResult.Files[filepath.Join(dc.BaseDir, "k8s", "rbac", namespace, "roles.json")] = jsonResult
					}
				}
				ch <- jobResult
			},
		},
		{
			Name:    "serviceaccounts-list",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				for _, namespace := range dc.Namespaces {
					result, err := dc.K8sCoreClientSet.CoreV1().ServiceAccounts(namespace).List(ctx, metav1.ListOptions{})
					if err != nil {
						dc.Logger.Printf("\tCould not retrieve serviceaccounts list for namespace %s: %v\n", namespace, err)
					} else {
						jsonResult, _ := json.MarshalIndent(result, "", "  ")
						jobResult.Files[filepath.Join(dc.BaseDir, "k8s", "rbac", namespace, "serviceaccounts.json")] = jsonResult
					}
				}
				ch <- jobResult
			},
		},
		{
			Name:    "rolebindings-list",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				for _, namespace := range dc.Namespaces {
					result, err := dc.K8sCoreClientSet.RbacV1().RoleBindings(namespace).List(ctx, metav1.ListOptions{})
					if err != nil {
						dc.Logger.Printf("\tCould not retrieve role bindings list for namespace %s: %v\n", namespace, err)
					} else {
						jsonResult, _ := json.MarshalIndent(result, "", "  ")
						jobResult.Files[filepath.Join(dc.BaseDir, "k8s", "rbac", namespace, "rolebindings.json")] = jsonResult
					}
				}
				ch <- jobResult
			},
		},
		{
			Name:    "k8s-version",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				result, err := dc.K8sCoreClientSet.Discovery().ServerVersion()
				if err != nil {
					dc.Logger.Printf("\tCould not retrieve server version: %v\n", err)
				} else {
					jsonResult, _ := json.MarshalIndent(result, "", "  ")
					jobResult.Files[filepath.Join(dc.BaseDir, "k8s", "version.json")] = jsonResult
				}
				ch <- jobResult
			},
		},
		{
			Name:    "crd-info",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				result, err := dc.K8sCrdClientSet.ApiextensionsV1().CustomResourceDefinitions().List(ctx, metav1.ListOptions{})
				if err != nil {
					dc.Logger.Printf("\tCould not retrieve crd data: %v\n", err)
				} else {
					jsonResult, _ := json.MarshalIndent(result, "", "  ")
					jobResult.Files[filepath.Join(dc.BaseDir, "k8s", "crd.json")] = jsonResult
				}
				ch <- jobResult
			},
		},
		{
			Name:    "clusterroles-info",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				result, err := dc.K8sCoreClientSet.RbacV1().ClusterRoles().List(ctx, metav1.ListOptions{})
				if err != nil {
					dc.Logger.Printf("\tCould not retrieve clusterroles data: %v\n", err)
				} else {
					jsonResult, _ := json.MarshalIndent(result, "", "  ")
					jobResult.Files[filepath.Join(dc.BaseDir, "k8s", "rbac", "clusterroles.json")] = jsonResult
				}
				ch <- jobResult
			},
		},
		{
			Name:    "clusterroles-bindings-info",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				result, err := dc.K8sCoreClientSet.RbacV1().ClusterRoleBindings().List(ctx, metav1.ListOptions{})
				if err != nil {
					dc.Logger.Printf("\tCould not retrieve clusterroles binding data: %v\n", err)
				} else {
					jsonResult, _ := json.MarshalIndent(result, "", "  ")
					jobResult.Files[filepath.Join(dc.BaseDir, "k8s", "rbac", "clusterrolesbindings.json")] = jsonResult
				}
				ch <- jobResult
			},
		},
		{
			Name:    "nodes-info",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				result, err := dc.K8sCoreClientSet.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
				if err != nil {
					dc.Logger.Printf("\tCould not retrieve nodes information: %v\n", err)
				} else {
					jsonResult, _ := json.MarshalIndent(result, "", "  ")
					jobResult.Files[filepath.Join(dc.BaseDir, "k8s", "nodes.json")] = jsonResult
					nodeList := result

					var hostname string
					var platformType string
					if len(nodeList.Items) > 0 {
						// Establish a default hostname and platformType
						hostname = nodeList.Items[0].ObjectMeta.Name
						platformType = fmt.Sprintf("%s %s/%s",
							nodeList.Items[0].Status.NodeInfo.OSImage,
							nodeList.Items[0].Status.NodeInfo.OperatingSystem,
							nodeList.Items[0].Status.NodeInfo.Architecture)
					}

					// If a control-plane node is found, use its information for hostname and platformType
					for _, node := range nodeList.Items {
						labels := node.ObjectMeta.Labels
						if _, exists := labels["node-role.kubernetes.io/control-plane"]; exists {
							hostname = node.ObjectMeta.Name
							osImage := node.Status.NodeInfo.OSImage
							osType := node.Status.NodeInfo.OperatingSystem
							osArch := node.Status.NodeInfo.Architecture

							platformType = fmt.Sprintf("%s %s/%s", osImage, osType, osArch)
							break
						}
					}
					const platformInfoFilename = "platform_info.json"
					versionInfo, err := dc.K8sCoreClientSet.Discovery().ServerVersion()
					k8sVersion := ""
					if err == nil && versionInfo != nil {
						k8sVersion = versionInfo.GitVersion
					}

					platformInfo := data_collector.PlatformInfo{
						PlatformType: fmt.Sprintf("%s, k8s version: %s", platformType, k8sVersion),
						Hostname:     hostname,
						SerialNumber: "N/A",
					}

					platformInfoBytes, err := json.MarshalIndent(platformInfo, "", "  ")
					if err != nil {
						dc.Logger.Printf("\tCould not marshal platformInfo: %v\n", err)
					} else {
						jobResult.Files[filepath.Join(dc.BaseDir, platformInfoFilename)] = platformInfoBytes
					}
				}
				ch <- jobResult
			},
		},
		{
			Name:    "metrics-info",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				nodeMetrics, err := dc.K8sMetricsClientSet.MetricsV1beta1().NodeMetricses().List(ctx, metav1.ListOptions{})
				if err != nil {
					dc.Logger.Printf("\tCould not retrieve nodes metrics: %v\n", err)
				} else {
					jsonNodeMetrics, _ := json.MarshalIndent(nodeMetrics, "", "  ")
					jobResult.Files[filepath.Join(dc.BaseDir, "metrics", "node-resource-list.json")] = jsonNodeMetrics
				}
				for _, namespace := range dc.Namespaces {
					podMetrics, _ := dc.K8sMetricsClientSet.MetricsV1beta1().PodMetricses(namespace).List(ctx, metav1.ListOptions{})
					if err != nil {
						dc.Logger.Printf("\tCould not retrieve pods metrics for namespace %s: %v\n", namespace, err)
					} else {
						jsonPodMetrics, _ := json.MarshalIndent(podMetrics, "", "  ")
						jobResult.Files[filepath.Join(dc.BaseDir, "metrics", namespace, "pod-resource-list.json")] = jsonPodMetrics
					}
				}
				ch <- jobResult
			},
		},
		{
			Name:    "helm-info",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				settings := dc.K8sHelmClientSet[dc.Namespaces[0]].GetSettings()
				jsonSettings, err := json.MarshalIndent(settings, "", "  ")
				if err != nil {
					dc.Logger.Printf("\tCould not retrieve helm information: %v\n", err)
				} else {
					jobResult.Files[filepath.Join(dc.BaseDir, "helm", "settings.json")] = jsonSettings
				}
				ch <- jobResult
			},
		},
		{
			Name:    "helm-deployments",
			Timeout: time.Second * 10,
			Execute: func(dc *data_collector.DataCollector, ctx context.Context, ch chan JobResult) {
				jobResult := JobResult{Files: make(map[string][]byte), Error: nil}
				for _, namespace := range dc.Namespaces {
					releases, err := dc.K8sHelmClientSet[namespace].ListDeployedReleases()
					if err != nil {
						dc.Logger.Printf("\tCould not retrieve helm deployments for namespace %s: %v\n", namespace, err)
					} else {
						for _, release := range releases {
							jsonRelease, _ := json.MarshalIndent(release, "", "  ")
							jobResult.Files[filepath.Join(dc.BaseDir, "helm", namespace, release.Name+"_release.json")] = jsonRelease
							jobResult.Files[filepath.Join(dc.BaseDir, "helm", namespace, release.Name+"_manifest.txt")] = []byte(release.Manifest)
						}
					}
				}
				ch <- jobResult
			},
		},
	}
	return jobList
}

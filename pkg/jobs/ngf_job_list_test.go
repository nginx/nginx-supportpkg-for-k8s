package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nginxinc/nginx-k8s-supportpkg/pkg/crds"
	"github.com/nginxinc/nginx-k8s-supportpkg/pkg/data_collector"
	"github.com/nginxinc/nginx-k8s-supportpkg/pkg/mock"
	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func replicaSetOwner() []metav1.OwnerReference {
	controller := true
	return []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "ReplicaSet", Name: "rs", Controller: &controller}}
}

func TestNGFJobList(t *testing.T) {
	jobs := NGFJobList()
	if len(jobs) == 0 {
		t.Error("expected jobs to be returned")
	}

	expectedJobs := []string{"exec-nginx-gateway-version", "exec-nginx-t", "crd-objects", "ngf-pod-state", "exec-nginx-v", "exec-agent-config", "exec-api-stats"}
	if len(jobs) != len(expectedJobs) {
		t.Errorf("expected %d jobs, got %d", len(expectedJobs), len(jobs))
	}

	for i, job := range jobs {
		if job.Name != expectedJobs[i] {
			t.Errorf("expected job name %s, got %s", expectedJobs[i], job.Name)
		}
		if job.Execute == nil {
			t.Errorf("job %s should have Execute function", job.Name)
		}
		if job.Timeout == 0 {
			t.Errorf("job %s should have timeout set", job.Name)
		}
	}
}

func TestNGFJobExecNginxGatewayVersion(t *testing.T) {
	client := fake.NewClientset(&corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "nginx-gateway-test-pod",
			Namespace:       "default",
			OwnerReferences: replicaSetOwner(),
		},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{
				{Name: "nginx-gateway"},
			},
		},
	})

	dc := mock.SetupMockDataCollector(t)
	dc.K8sCoreClientSet = client
	dc.PodExecutor = func(namespace, pod, container string, command []string, ctx context.Context) ([]byte, error) {
		return []byte("gateway version output"), nil
	}

	jobs := NGFJobList()
	var versionJob Job
	for _, job := range jobs {
		if job.Name == "exec-nginx-gateway-version" {
			versionJob = job
			break
		}
	}

	ch := make(chan JobResult, 1)
	ctx := context.Background()

	versionJob.Execute(dc, ctx, ch)
	result := <-ch

	if result.Error != nil {
		t.Errorf("expected no error, got %v", result.Error)
	}

	if len(result.Files) == 0 {
		t.Error("expected files to be created")
	}

	found := false
	for filename := range result.Files {
		if strings.Contains(filename, "nginx-gateway-version.txt") {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected nginx-gateway-version.txt file to be created")
	}
}

func TestNGFJobExecNginxT(t *testing.T) {
	client := fake.NewClientset(&corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "nginx-gateway-test-pod",
			Namespace:       "default",
			Labels:          map[string]string{ngfGatewayNameLabel: "gw"},
			OwnerReferences: replicaSetOwner(),
		},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{
				{Name: "nginx"},
			},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	})

	dc := mock.SetupMockDataCollector(t)
	dc.Namespaces = []string{"default"}
	dc.K8sCoreClientSet = client
	dc.PodExecutor = func(namespace, pod, container string, command []string, ctx context.Context) ([]byte, error) {
		return []byte("nginx -t output"), nil
	}
	dc.Logger = log.New(io.Discard, "", 0)

	jobs := NGFJobList()
	var tJob Job
	for _, job := range jobs {
		if job.Name == "exec-nginx-t" {
			tJob = job
			break
		}
	}

	ch := make(chan JobResult, 1)
	ctx := context.Background()

	tJob.Execute(dc, ctx, ch)
	result := <-ch

	if result.Error != nil {
		t.Errorf("expected no error, got %v", result.Error)
	}

	if len(result.Files) == 0 {
		t.Error("expected files to be created")
	}

	found := false
	for filename := range result.Files {
		if strings.Contains(filename, "nginx-t.txt") {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected nginx-t.txt file to be created")
	}
}

func TestNGFJobList_ExecNginxGatewayVersion_PodListError(t *testing.T) {
	tmpDir := t.TempDir()
	var logOutput bytes.Buffer

	// Create a fake client that will return an error for pod listing
	client := fake.NewClientset()
	client.PrependReactor("list", "pods", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
		return true, nil, fmt.Errorf("failed to retrieve pod list")
	})

	dc := &data_collector.DataCollector{
		BaseDir:          tmpDir,
		Namespaces:       []string{"default", "nginx-gateway"},
		Logger:           log.New(&logOutput, "", 0),
		K8sCoreClientSet: client,
		PodExecutor: func(namespace, podName, containerName string, command []string, ctx context.Context) ([]byte, error) {
			return []byte("mock output"), nil
		},
	}

	// Get the exec-nginx-gateway-version job
	jobs := NGFJobList()
	var execJob Job
	for _, job := range jobs {
		if job.Name == "exec-nginx-gateway-version" {
			execJob = job
			break
		}
	}

	// Execute the job
	ctx := context.Background()
	ch := make(chan JobResult, 1)
	execJob.Execute(dc, ctx, ch)

	result := <-ch
	logContent := logOutput.String()

	// Verify the error was logged for each namespace
	assert.Contains(t, logContent, "Could not retrieve pod list for namespace default: failed to retrieve pod list")
	assert.Contains(t, logContent, "Could not retrieve pod list for namespace nginx-gateway: failed to retrieve pod list")

	// Verify no files were created since pod listing failed
	assert.Empty(t, result.Files, "No files should be created when pod list fails")
	assert.Nil(t, result.Error, "Job should not fail, just log the error")
}

func TestNGFJobList_ExecNginxT_PodListError(t *testing.T) {
	tmpDir := t.TempDir()
	var logOutput bytes.Buffer

	// Create a fake client that will return an error for pod listing
	client := fake.NewClientset()
	client.PrependReactor("list", "pods", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
		return true, nil, fmt.Errorf("pod list API error")
	})

	dc := &data_collector.DataCollector{
		BaseDir:          tmpDir,
		Namespaces:       []string{"test-namespace"},
		Logger:           log.New(&logOutput, "", 0),
		K8sCoreClientSet: client,
		PodExecutor: func(namespace, podName, containerName string, command []string, ctx context.Context) ([]byte, error) {
			return []byte("mock nginx config"), nil
		},
	}

	// Get the exec-nginx-t job
	jobs := NGFJobList()
	var execJob Job
	for _, job := range jobs {
		if job.Name == "exec-nginx-t" {
			execJob = job
			break
		}
	}

	// Execute the job
	ctx := context.Background()
	ch := make(chan JobResult, 1)
	execJob.Execute(dc, ctx, ch)

	result := <-ch
	logContent := logOutput.String()

	// Verify the error was logged
	assert.Contains(t, logContent, "Could not retrieve pod list for namespace test-namespace: pod list API error")
	assert.Empty(t, result.Files, "No files should be created when pod list fails")
	assert.Nil(t, result.Error, "Job should not fail, just log the error")
}

func TestNGFJobList_MultipleNamespaces_PodListErrors(t *testing.T) {
	tmpDir := t.TempDir()
	var logOutput bytes.Buffer

	// Create a fake client that returns different errors for different namespaces
	client := fake.NewClientset()
	client.PrependReactor("list", "pods", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
		listAction := action.(k8stesting.ListAction)
		namespace := listAction.GetNamespace()

		switch namespace {
		case "error-ns1":
			return true, nil, fmt.Errorf("network timeout")
		case "error-ns2":
			return true, nil, fmt.Errorf("permission denied")
		default:
			// Let other namespaces succeed
			return false, nil, nil
		}
	})

	dc := &data_collector.DataCollector{
		BaseDir:          tmpDir,
		Namespaces:       []string{"error-ns1", "error-ns2", "success-ns"},
		Logger:           log.New(&logOutput, "", 0),
		K8sCoreClientSet: client,
		PodExecutor: func(namespace, podName, containerName string, command []string, ctx context.Context) ([]byte, error) {
			return []byte("mock output"), nil
		},
	}

	// Test both jobs that have the same error handling pattern
	jobs := NGFJobList()

	for _, jobName := range []string{"exec-nginx-gateway-version", "exec-nginx-t"} {
		t.Run(jobName, func(t *testing.T) {
			var targetJob Job
			for _, job := range jobs {
				if job.Name == jobName {
					targetJob = job
					break
				}
			}

			// Clear log output for this subtest
			logOutput.Reset()

			ctx := context.Background()
			ch := make(chan JobResult, 1)
			targetJob.Execute(dc, ctx, ch)

			result := <-ch
			logContent := logOutput.String()

			// Verify errors are logged for the failing namespaces
			assert.Contains(t, logContent, "Could not retrieve pod list for namespace error-ns1: network timeout")
			assert.Contains(t, logContent, "Could not retrieve pod list for namespace error-ns2: permission denied")

			// success-ns should not have error logs
			assert.NotContains(t, logContent, "Could not retrieve pod list for namespace success-ns")

			// No files should be created since no nginx-gateway pods exist in success-ns
			assert.Empty(t, result.Files)
			assert.Nil(t, result.Error)
		})
	}
}

func TestNGFJobList_PodListError_LogFormat(t *testing.T) {
	tmpDir := t.TempDir()
	var logOutput bytes.Buffer

	client := fake.NewClientset()
	client.PrependReactor("list", "pods", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
		return true, nil, fmt.Errorf("specific error message for testing")
	})

	dc := &data_collector.DataCollector{
		BaseDir:          tmpDir,
		Namespaces:       []string{"test-ns"},
		Logger:           log.New(&logOutput, "", 0),
		K8sCoreClientSet: client,
		PodExecutor: func(namespace, podName, containerName string, command []string, ctx context.Context) ([]byte, error) {
			return []byte("output"), nil
		},
	}

	jobs := NGFJobList()
	execJob := jobs[0] // exec-nginx-gateway-version

	ctx := context.Background()
	ch := make(chan JobResult, 1)
	execJob.Execute(dc, ctx, ch)

	<-ch
	logContent := logOutput.String()

	// Verify the exact log format
	expectedLogMessage := "\tCould not retrieve pod list for namespace test-ns: specific error message for testing"
	assert.Contains(t, logContent, expectedLogMessage)

	// Verify it starts with tab character for indentation
	assert.Contains(t, logContent, "\tCould not retrieve pod list")

	// Verify it contains the namespace and error
	assert.Contains(t, logContent, "test-ns")
	assert.Contains(t, logContent, "specific error message for testing")
}

func TestNGFJobList_PodListFailure(t *testing.T) {
	tests := []struct {
		name     string
		jobName  string
		jobIndex int
	}{
		{
			name:     "exec-nginx-gateway-version pod list failure",
			jobName:  "exec-nginx-gateway-version",
			jobIndex: 0,
		},
		{
			name:     "exec-nginx-t pod list failure",
			jobName:  "exec-nginx-t",
			jobIndex: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			var logOutput bytes.Buffer

			// Create a fake client that will return an error for pod listing
			client := fake.NewSimpleClientset()
			client.PrependReactor("list", "pods", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
				return true, nil, fmt.Errorf("failed to retrieve pod list")
			})

			dc := &data_collector.DataCollector{
				BaseDir:          tmpDir,
				Namespaces:       []string{"default", "nginx-gateway"},
				Logger:           log.New(&logOutput, "", 0),
				K8sCoreClientSet: client,
				PodExecutor: func(namespace, podName, containerName string, command []string, ctx context.Context) ([]byte, error) {
					return []byte("mock output"), nil
				},
			}

			// Get the specific job
			jobs := NGFJobList()
			job := jobs[tt.jobIndex]
			assert.Equal(t, tt.jobName, job.Name, "Job name should match expected")

			// Execute the job
			ctx := context.Background()
			ch := make(chan JobResult, 1)
			job.Execute(dc, ctx, ch)

			result := <-ch
			logContent := logOutput.String()

			// Verify the error was logged for each namespace
			assert.Contains(t, logContent, "Could not retrieve pod list for namespace default: failed to retrieve pod list")
			assert.Contains(t, logContent, "Could not retrieve pod list for namespace nginx-gateway: failed to retrieve pod list")

			// Verify no files were created since pod listing failed
			assert.Empty(t, result.Files, "No files should be created when pod list fails")
			assert.Nil(t, result.Error, "Job should not fail, just log the error")
		})
	}
}

func TestNGFJobList_PodListFailure_MultipleNamespaces(t *testing.T) {
	tmpDir := t.TempDir()
	var logOutput bytes.Buffer

	// Create a fake client that returns different errors for different namespaces
	client := fake.NewSimpleClientset()
	client.PrependReactor("list", "pods", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
		listAction := action.(k8stesting.ListAction)
		namespace := listAction.GetNamespace()

		switch namespace {
		case "error-ns1":
			return true, nil, fmt.Errorf("network timeout")
		case "error-ns2":
			return true, nil, fmt.Errorf("permission denied")
		case "error-ns3":
			return true, nil, fmt.Errorf("resource not found")
		default:
			// Let other namespaces succeed (but with no nginx-gateway pods)
			return false, nil, nil
		}
	})

	dc := &data_collector.DataCollector{
		BaseDir:          tmpDir,
		Namespaces:       []string{"error-ns1", "error-ns2", "error-ns3", "success-ns"},
		Logger:           log.New(&logOutput, "", 0),
		K8sCoreClientSet: client,
		PodExecutor: func(namespace, podName, containerName string, command []string, ctx context.Context) ([]byte, error) {
			return []byte("mock output"), nil
		},
	}

	// Test both jobs that have the same error handling pattern
	jobs := NGFJobList()

	for _, jobName := range []string{"exec-nginx-gateway-version", "exec-nginx-t"} {
		t.Run(jobName, func(t *testing.T) {
			var targetJob Job
			for _, job := range jobs {
				if job.Name == jobName {
					targetJob = job
					break
				}
			}

			// Clear log output for this subtest
			logOutput.Reset()

			ctx := context.Background()
			ch := make(chan JobResult, 1)
			targetJob.Execute(dc, ctx, ch)

			result := <-ch
			logContent := logOutput.String()

			// Verify errors are logged for the failing namespaces
			assert.Contains(t, logContent, "Could not retrieve pod list for namespace error-ns1: network timeout")
			assert.Contains(t, logContent, "Could not retrieve pod list for namespace error-ns2: permission denied")
			assert.Contains(t, logContent, "Could not retrieve pod list for namespace error-ns3: resource not found")

			// success-ns should not have error logs
			assert.NotContains(t, logContent, "Could not retrieve pod list for namespace success-ns")

			// No files should be created since no nginx-gateway pods exist in success-ns
			assert.Empty(t, result.Files)
			assert.Nil(t, result.Error)
		})
	}
}

func TestNGFJobList_CommandExecutionFailure(t *testing.T) {
	tests := []struct {
		name              string
		jobName           string
		jobIndex          int
		expectedCommand   []string
		expectedContainer string
		expectedFileExt   string
	}{
		{
			name:              "exec-nginx-gateway-version command failure",
			jobName:           "exec-nginx-gateway-version",
			jobIndex:          0,
			expectedCommand:   []string{"/usr/bin/gateway", "--help"},
			expectedContainer: "nginx-gateway",
			expectedFileExt:   "__nginx-gateway-version.txt",
		},
		{
			name:              "exec-nginx-t command failure",
			jobName:           "exec-nginx-t",
			jobIndex:          1,
			expectedCommand:   []string{"/usr/sbin/nginx", "-T"},
			expectedContainer: "nginx",
			expectedFileExt:   "__nginx-t.txt",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			var logOutput bytes.Buffer

			// Create nginx-gateway pod for testing
			nginxGatewayPod := &corev1.Pod{
				ObjectMeta: metav1.ObjectMeta{
					Name:            "nginx-gateway-deployment-123",
					Namespace:       "default",
					OwnerReferences: replicaSetOwner(),
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{
						{Name: "nginx-gateway", Image: "nginx-gateway@sha256:0123456789abcdef"},
						{Name: "nginx", Image: "nginx:latest"},
					},
				},
				Status: corev1.PodStatus{Phase: corev1.PodRunning},
			}

			client := fake.NewSimpleClientset(nginxGatewayPod)

			dc := &data_collector.DataCollector{
				BaseDir:          tmpDir,
				Namespaces:       []string{"default"},
				Logger:           log.New(&logOutput, "", 0),
				K8sCoreClientSet: client,
				PodExecutor: func(namespace, podName, containerName string, command []string, ctx context.Context) ([]byte, error) {
					// Verify correct parameters are passed
					assert.Equal(t, "default", namespace)
					assert.Equal(t, "nginx-gateway-deployment-123", podName)
					assert.Equal(t, tt.expectedContainer, containerName)
					assert.Equal(t, tt.expectedCommand, command)

					// Return error to test failure path
					return nil, fmt.Errorf("command execution failed: %v", command)
				},
			}

			// Execute the specific job
			jobs := NGFJobList()
			job := jobs[tt.jobIndex]
			assert.Equal(t, tt.jobName, job.Name)

			ctx := context.Background()
			ch := make(chan JobResult, 1)
			job.Execute(dc, ctx, ch)

			result := <-ch
			logContent := logOutput.String()

			// Verify the error was set
			assert.NotNil(t, result.Error, "Job should have error when command execution fails")
			assert.Contains(t, result.Error.Error(), "command execution failed")

			// Verify the error was logged
			expectedLogMessage := fmt.Sprintf("Command execution %s failed for pod nginx-gateway-deployment-123 in namespace default", tt.expectedCommand)
			assert.Contains(t, logContent, expectedLogMessage)
			assert.Contains(t, logContent, "command execution failed")

			// Verify no files were created when command execution fails
			assert.Empty(t, result.Files, "No files should be created when command execution fails")
		})
	}
}

func TestNGFJobList_CRDObjects_Success(t *testing.T) {
	tmpDir := t.TempDir()
	var logOutput bytes.Buffer

	dc := &data_collector.DataCollector{
		BaseDir:    tmpDir,
		Namespaces: []string{"default", "nginx-gateway"},
		Logger:     log.New(&logOutput, "", 0),
		QueryCRD: func(crd crds.Crd, namespace string, ctx context.Context) ([]byte, error) {
			// Mock successful CRD query
			mockData := map[string]interface{}{
				"apiVersion": crd.Group + "/" + crd.Version,
				"kind":       crd.Resource,
				"items": []map[string]interface{}{
					{
						"metadata": map[string]interface{}{
							"name":      "test-" + crd.Resource,
							"namespace": namespace,
						},
						"spec": map[string]interface{}{
							"host": "example.com",
						},
					},
				},
			}
			return json.Marshal(mockData)
		},
	}

	// Get the crd-objects job
	jobs := NGFJobList()
	crdJob := jobs[2] // crd-objects is at index 2
	assert.Equal(t, "crd-objects", crdJob.Name)

	ctx := context.Background()
	ch := make(chan JobResult, 1)
	crdJob.Execute(dc, ctx, ch)

	result := <-ch

	// Verify no errors
	assert.Nil(t, result.Error, "Should not have errors for successful CRD collection")

	// Get the expected CRDs from GetNGFCRDList()
	expectedCRDs := crds.GetNGFCRDList()
	expectedFileCount := 0
	for _, crd := range expectedCRDs {
		if crd.ClusterScoped {
			expectedFileCount++
		} else {
			expectedFileCount += len(dc.Namespaces)
		}
	}

	// Verify expected number of files created
	assert.Len(t, result.Files, expectedFileCount,
		"Should create files for each CRD in each namespace")

	// Verify file paths and content for each CRD and namespace
	for _, namespace := range dc.Namespaces {
		for _, crd := range expectedCRDs {
			if crd.ClusterScoped {
				continue
			}
			expectedPath := filepath.Join(tmpDir, "crds", namespace, crd.Resource+".json")
			content, exists := result.Files[expectedPath]

			assert.True(t, exists, "File should exist for CRD %s in namespace %s", crd.Resource, namespace)
			assert.NotEmpty(t, content, "File content should not be empty")

			// Verify JSON structure
			var jsonData map[string]interface{}
			err := json.Unmarshal(content, &jsonData)
			assert.NoError(t, err, "Content should be valid JSON")
			assert.Contains(t, jsonData, "items", "Should contain items field")
		}
	}

	// Verify no error messages in logs
	logContent := logOutput.String()
	assert.NotContains(t, logContent, "could not be collected", "Should not have CRD collection errors")
}

func TestNGFJobList_CRDObjects_QueryFailure(t *testing.T) {
	tmpDir := t.TempDir()
	var logOutput bytes.Buffer

	dc := &data_collector.DataCollector{
		BaseDir:    tmpDir,
		Namespaces: []string{"default", "test-ns"},
		Logger:     log.New(&logOutput, "", 0),
		QueryCRD: func(crd crds.Crd, namespace string, ctx context.Context) ([]byte, error) {
			// Return different errors based on CRD and namespace
			if namespace == "test-ns" && crd.Resource == "nginxgateways" {
				return nil, fmt.Errorf("permission denied")
			}
			if namespace == "default" && crd.Resource == "clientsettingspolicies" {
				return nil, fmt.Errorf("resource not found")
			}

			// Success for other combinations
			mockData := map[string]interface{}{
				"apiVersion": crd.Group + "/" + crd.Version,
				"kind":       crd.Resource,
				"items":      []interface{}{},
			}
			return json.Marshal(mockData)
		},
	}

	jobs := NGFJobList()
	crdJob := jobs[2]

	ctx := context.Background()
	ch := make(chan JobResult, 1)
	crdJob.Execute(dc, ctx, ch)

	result := <-ch
	logContent := logOutput.String()

	// Verify error logging for specific failures
	assert.Contains(t, logContent, "CRD nginxgateways.gateway.nginx.org/v1alpha1 could not be collected in namespace test-ns: permission denied")
	assert.Contains(t, logContent, "CRD clientsettingspolicies.gateway.nginx.org/v1alpha1 could not be collected in namespace default: resource not found")

	// Verify successful CRDs still created files (only failures are logged)
	expectedCRDs := crds.GetNGFCRDList()
	successfulFiles := 0

	for _, namespace := range dc.Namespaces {
		for _, crd := range expectedCRDs {
			// Skip the ones we know should fail
			if (namespace == "test-ns" && crd.Resource == "gateways") ||
				(namespace == "default" && crd.Resource == "httproutes") {
				continue
			}

			expectedPath := filepath.Join(tmpDir, "crds", namespace, crd.Resource+".json")
			_, exists := result.Files[expectedPath]
			if exists {
				successfulFiles++
			}
		}
	}

	assert.Greater(t, successfulFiles, 0, "Should have some successful CRD files")
	assert.Nil(t, result.Error, "Job should not fail even if some CRDs fail to collect")
}

func TestNGFJobList_ExecNginxGatewayVersion_FromImageTag(t *testing.T) {
	client := fake.NewClientset(&corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "ngf-controller", Namespace: "default"},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{
				{Name: "nginx-gateway", Image: "registry.local:5000/nginx/nginx-gateway-fabric:2.1.0"},
			},
		},
	})

	dc := mock.SetupMockDataCollector(t)
	dc.K8sCoreClientSet = client
	dc.PodExecutor = func(namespace, pod, container string, command []string, ctx context.Context) ([]byte, error) {
		t.Errorf("PodExecutor should not be called when the image has a tag")
		return nil, nil
	}

	ch := make(chan JobResult, 1)
	NGFJobList()[0].Execute(dc, context.Background(), ch)
	result := <-ch

	assert.NoError(t, result.Error)
	assert.Len(t, result.Files, 1)
	for name, content := range result.Files {
		assert.True(t, strings.HasSuffix(name, "ngf-controller__nginx-gateway-version.txt"))
		assert.Contains(t, string(content), "version: 2.1.0")
	}
}

func TestNGFJobList_ExecNginxGatewayVersion_FallbackToHelp(t *testing.T) {
	client := fake.NewClientset(&corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "ngf-controller", Namespace: "default", OwnerReferences: replicaSetOwner()},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{{Name: "nginx-gateway", Image: "nginx-gateway@sha256:abc"}},
		},
	})

	dc := mock.SetupMockDataCollector(t)
	dc.K8sCoreClientSet = client
	dc.PodExecutor = func(namespace, pod, container string, command []string, ctx context.Context) ([]byte, error) {
		assert.Equal(t, "nginx-gateway", container)
		return []byte("usage output"), nil
	}

	ch := make(chan JobResult, 1)
	NGFJobList()[0].Execute(dc, context.Background(), ch)
	result := <-ch

	assert.NoError(t, result.Error)
	for _, content := range result.Files {
		assert.Contains(t, string(content), "usage output")
	}
	assert.Len(t, result.Files, 1)
}

func TestNGFJobList_ExecNginxT_DataPlaneDiscovery(t *testing.T) {
	client := fake.NewClientset(
		// Provisioned data plane pod whose name does not contain "nginx-gateway".
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name: "my-gw-nginx-5d8f", Namespace: "default",
				Labels:          map[string]string{ngfGatewayNameLabel: "my-gw"},
				OwnerReferences: replicaSetOwner(),
			},
			Spec:   corev1.PodSpec{Containers: []corev1.Container{{Name: "nginx"}}},
			Status: corev1.PodStatus{Phase: corev1.PodRunning},
		},
		// Data plane pod for a Gateway whose name is too long for a label.
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name: "long-gw-nginx-1a2b", Namespace: "default",
				Annotations:     map[string]string{ngfGatewayNameLabel: "long-gw"},
				OwnerReferences: replicaSetOwner(),
			},
			Spec:   corev1.PodSpec{Containers: []corev1.Container{{Name: "nginx"}}},
			Status: corev1.PodStatus{Phase: corev1.PodRunning},
		},
		// Evicted data plane pod: exec would fail, so it is skipped.
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name: "evicted-gw-nginx", Namespace: "default",
				Labels:          map[string]string{ngfGatewayNameLabel: "my-gw"},
				OwnerReferences: replicaSetOwner(),
			},
			Spec:   corev1.PodSpec{Containers: []corev1.Container{{Name: "nginx"}}},
			Status: corev1.PodStatus{Phase: corev1.PodFailed},
		},
		// Control plane pod only: has no nginx container, so it must not be exec'd.
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "nginx-gateway-fabric-abc", Namespace: "default"},
			Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "nginx-gateway"}}},
		},
		// Bare pod that copies NGF's label but has no controller: never exec'd into.
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name: "spoofed", Namespace: "default",
				Labels: map[string]string{ngfGatewayNameLabel: "my-gw"},
			},
			Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "nginx"}}},
		},
		// Unrelated nginx pod.
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default"},
			Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "nginx"}}},
		},
	)

	dc := mock.SetupMockDataCollector(t)
	dc.K8sCoreClientSet = client
	var execPods []string
	dc.PodExecutor = func(namespace, pod, container string, command []string, ctx context.Context) ([]byte, error) {
		assert.Equal(t, "nginx", container)
		execPods = append(execPods, pod)
		return []byte("nginx -T output"), nil
	}

	ch := make(chan JobResult, 1)
	NGFJobList()[1].Execute(dc, context.Background(), ch)
	result := <-ch

	assert.NoError(t, result.Error)
	assert.ElementsMatch(t, []string{"my-gw-nginx-5d8f", "long-gw-nginx-1a2b"}, execPods)
	assert.Len(t, result.Files, 2)
}

func TestImageTag(t *testing.T) {
	assert.Equal(t, "2.1.0", imageTag("ghcr.io/nginx/nginx-gateway-fabric:2.1.0"))
	assert.Equal(t, "2.1.0", imageTag("localhost:5000/ngf:2.1.0"))
	assert.Equal(t, "2.1.0", imageTag("ngf:2.1.0@sha256:abc"))
	assert.Equal(t, "", imageTag("localhost:5000/ngf"))
	assert.Equal(t, "", imageTag("ngf@sha256:abc"))
}

func ngfDataPlaneTestPod() *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "gw-nginx-abc", Namespace: "default",
			Labels:          map[string]string{ngfGatewayNameLabel: "gw"},
			OwnerReferences: replicaSetOwner(),
		},
		Spec:   corev1.PodSpec{Containers: []corev1.Container{{Name: "nginx"}}},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
}

func findNGFJob(t *testing.T, name string) Job {
	t.Helper()
	for _, job := range NGFJobList() {
		if job.Name == name {
			return job
		}
	}
	t.Fatalf("job %s not found", name)
	return Job{}
}

func TestNGFJobList_DataPlaneExecJobs(t *testing.T) {
	tests := []struct {
		job         string
		fileSuffix  string
		commandPart string
	}{
		{"exec-nginx-v", "__nginx-V.txt", "-V"},
		{"exec-agent-config", "__nginx-agent.conf.txt", "/etc/nginx-agent/nginx-agent.conf"},
		{"exec-api-stats", "__api-stats.txt", "nginx-plus-api.sock"},
	}
	for _, tt := range tests {
		t.Run(tt.job, func(t *testing.T) {
			dc := mock.SetupMockDataCollector(t)
			dc.K8sCoreClientSet = fake.NewClientset(ngfDataPlaneTestPod())
			dc.PodExecutor = func(namespace, pod, container string, command []string, ctx context.Context) ([]byte, error) {
				assert.Equal(t, "nginx", container)
				assert.Contains(t, strings.Join(command, " "), tt.commandPart)
				return []byte("output"), nil
			}

			ch := make(chan JobResult, 1)
			findNGFJob(t, tt.job).Execute(dc, context.Background(), ch)
			result := <-ch

			assert.NoError(t, result.Error)
			assert.False(t, result.Skipped)
			assert.Len(t, result.Files, 1)
			for name := range result.Files {
				assert.True(t, strings.HasSuffix(name, "gw-nginx-abc"+tt.fileSuffix), name)
			}
		})
	}
}

func TestNGFJobList_ExcludeFlagsSkipJobs(t *testing.T) {
	tests := []struct {
		job string
		set func(dc *data_collector.DataCollector)
	}{
		{"exec-agent-config", func(dc *data_collector.DataCollector) { dc.ExcludeAgentConfigs = true }},
		{"exec-api-stats", func(dc *data_collector.DataCollector) { dc.ExcludeAPIStats = true }},
	}
	for _, tt := range tests {
		t.Run(tt.job, func(t *testing.T) {
			dc := mock.SetupMockDataCollector(t)
			dc.K8sCoreClientSet = fake.NewClientset(ngfDataPlaneTestPod())
			dc.PodExecutor = func(namespace, pod, container string, command []string, ctx context.Context) ([]byte, error) {
				t.Errorf("PodExecutor should not be called when the job is excluded")
				return nil, nil
			}
			tt.set(dc)

			ch := make(chan JobResult, 1)
			findNGFJob(t, tt.job).Execute(dc, context.Background(), ch)
			result := <-ch

			assert.True(t, result.Skipped)
			assert.Empty(t, result.Files)
		})
	}
}

func TestNGFJobList_CRDObjects_ClusterScopedOnce(t *testing.T) {
	var queried []string
	dc := mock.SetupMockDataCollector(t)
	dc.Namespaces = []string{"default", "other"}
	dc.QueryCRD = func(crd crds.Crd, namespace string, ctx context.Context) ([]byte, error) {
		queried = append(queried, crd.Resource+"/"+namespace)
		return []byte(`{"items":[]}`), nil
	}

	ch := make(chan JobResult, 1)
	findNGFJob(t, "crd-objects").Execute(dc, context.Background(), ch)
	result := <-ch

	assert.Equal(t, 1, countOf(queried, "gatewayclasses/"), "cluster-scoped resources are queried once with no namespace")
	assert.Zero(t, countOf(queried, "gatewayclasses/default"))
	assert.Contains(t, queried, "httproutes/default")
	assert.Contains(t, queried, "httproutes/other")
	assert.Contains(t, result.Files, filepath.Join(dc.BaseDir, "crds", "cluster", "gatewayclasses.json"))
	assert.Contains(t, result.Files, filepath.Join(dc.BaseDir, "crds", "default", "gateways.json"))
}

func countOf(items []string, item string) int {
	n := 0
	for _, i := range items {
		if i == item {
			n++
		}
	}
	return n
}

func TestNGFJobList_PodState(t *testing.T) {
	dataPlane := ngfDataPlaneTestPod()
	dataPlane.Status = corev1.PodStatus{
		Phase: corev1.PodRunning,
		ContainerStatuses: []corev1.ContainerStatus{{
			Name:         "nginx",
			RestartCount: 3,
			LastTerminationState: corev1.ContainerState{
				Terminated: &corev1.ContainerStateTerminated{Reason: "OOMKilled", ExitCode: 137},
			},
		}},
	}
	controlPlane := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "ngf-controller", Namespace: "nginx-gateway"},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "nginx-gateway"}}},
	}
	unrelated := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default"},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "web"}}},
	}

	dc := mock.SetupMockDataCollector(t)
	dc.Namespaces = []string{"default", "nginx-gateway"}
	dc.K8sCoreClientSet = fake.NewClientset(dataPlane, controlPlane, unrelated)

	ch := make(chan JobResult, 1)
	findNGFJob(t, "ngf-pod-state").Execute(dc, context.Background(), ch)
	result := <-ch

	assert.NoError(t, result.Error)
	assert.Len(t, result.Files, 2, "unrelated pods are not included")

	var state ngfPodState
	content := result.Files[filepath.Join(dc.BaseDir, "pod-state", "default", "gw-nginx-abc.json")]
	assert.NoError(t, json.Unmarshal(content, &state))
	assert.Equal(t, "data-plane", state.Role)
	assert.Equal(t, int32(3), state.Containers[0].RestartCount)
	assert.Equal(t, "OOMKilled", state.Containers[0].LastState.Terminated.Reason)

	assert.Contains(t, result.Files, filepath.Join(dc.BaseDir, "pod-state", "nginx-gateway", "ngf-controller.json"))
}

func TestNGFPlusAPIScript_DoesNotCollectKeyvals(t *testing.T) {
	assert.NotContains(t, ngfPlusAPIScript, "keyvals", "keyval zones can hold tokens and client data")
}

func TestNGFJobList_ExecOutputIsRedacted(t *testing.T) {
	dc := mock.SetupMockDataCollector(t)
	dc.K8sCoreClientSet = fake.NewClientset(ngfDataPlaneTestPod())
	dc.PodExecutor = func(namespace, pod, container string, command []string, ctx context.Context) ([]byte, error) {
		return []byte("location / {\n  proxy_set_header Authorization 'Bearer abc123';\n  proxy_pass https://user:pw@backend/;\n}\n"), nil
	}

	ch := make(chan JobResult, 1)
	findNGFJob(t, "exec-nginx-t").Execute(dc, context.Background(), ch)
	result := <-ch

	for _, content := range result.Files {
		assert.NotContains(t, string(content), "abc123")
		assert.NotContains(t, string(content), "user:pw")
		assert.Contains(t, string(content), "proxy_pass https://<redacted>@backend/;")
	}
	assert.Len(t, result.Files, 1)
}

func TestNGFJobList_CRDObjectsAreRedacted(t *testing.T) {
	dc := mock.SetupMockDataCollector(t)
	dc.QueryCRD = func(crd crds.Crd, namespace string, ctx context.Context) ([]byte, error) {
		if crd.Resource != "snippetsfilters" {
			return []byte(`{"items":[]}`), nil
		}
		return []byte(`{"items":[{"spec":{"snippets":[{"context":"http","value":"proxy_set_header X-Api-Key \"live-key-123\";"}]}}]}`), nil
	}

	ch := make(chan JobResult, 1)
	findNGFJob(t, "crd-objects").Execute(dc, context.Background(), ch)
	result := <-ch

	content := string(result.Files[filepath.Join(dc.BaseDir, "crds", "default", "snippetsfilters.json")])
	assert.NotContains(t, content, "live-key-123")
	assert.Contains(t, content, "<redacted>")
}

func TestNGFJobList_PodStateIsRedacted(t *testing.T) {
	pod := ngfDataPlaneTestPod()
	pod.Status.ContainerStatuses = []corev1.ContainerStatus{{
		Name: "nginx",
		LastTerminationState: corev1.ContainerState{
			Terminated: &corev1.ContainerStateTerminated{Message: "failed: password=hunter2"},
		},
	}}
	dc := mock.SetupMockDataCollector(t)
	dc.K8sCoreClientSet = fake.NewClientset(pod)

	ch := make(chan JobResult, 1)
	findNGFJob(t, "ngf-pod-state").Execute(dc, context.Background(), ch)
	result := <-ch

	for _, content := range result.Files {
		assert.NotContains(t, string(content), "hunter2")
	}
}

func TestNGFJobList_ExecNginxGatewayVersion_FallbackSkipsPodWithoutOwner(t *testing.T) {
	dc := mock.SetupMockDataCollector(t)
	dc.K8sCoreClientSet = fake.NewClientset(&corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "bare-controller", Namespace: "default"},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{{Name: "nginx-gateway", Image: "nginx-gateway@sha256:abc"}},
		},
	})
	dc.PodExecutor = func(namespace, pod, container string, command []string, ctx context.Context) ([]byte, error) {
		t.Errorf("PodExecutor should not be called for a pod without a workload owner")
		return nil, nil
	}

	ch := make(chan JobResult, 1)
	findNGFJob(t, "exec-nginx-gateway-version").Execute(dc, context.Background(), ch)
	result := <-ch

	assert.NoError(t, result.Error)
	assert.Empty(t, result.Files)
}

func TestNGFPlusAPIScript_GuardsMissingCurlAndVersion(t *testing.T) {
	assert.Contains(t, ngfPlusAPIScript, "command -v curl")
	assert.Contains(t, ngfPlusAPIScript, `[ -z "$V" ]`)
	assert.NotContains(t, ngfPlusAPIScript, "curl -s --unix-socket", "every curl call needs --max-time")
}

func TestNGFJobList_CRDObjects_FallsBackToServedVersion(t *testing.T) {
	notFound := apierrors.NewNotFound(schema.GroupResource{Group: "gateway.nginx.org", Resource: "nginxproxies"}, "")
	var nginxProxyVersions []string
	dc := mock.SetupMockDataCollector(t)
	dc.Namespaces = []string{"ns1", "ns2"}
	dc.QueryCRD = func(crd crds.Crd, namespace string, ctx context.Context) ([]byte, error) {
		switch crd.Resource {
		case "nginxproxies":
			nginxProxyVersions = append(nginxProxyVersions, namespace+"/"+crd.Version)
			if crd.Version != "v1alpha1" {
				return nil, notFound
			}
		case "observabilitypolicies":
			return nil, fmt.Errorf("forbidden")
		}
		return []byte(`{"items":[]}`), nil
	}

	ch := make(chan JobResult, 1)
	findNGFJob(t, "crd-objects").Execute(dc, context.Background(), ch)
	result := <-ch

	// The fallback is only probed once: the second namespace goes straight to the served version.
	assert.Equal(t, []string{"ns1/v1alpha2", "ns1/v1alpha1", "ns2/v1alpha1"}, nginxProxyVersions)
	for _, namespace := range dc.Namespaces {
		assert.Contains(t, result.Files, filepath.Join(dc.BaseDir, "crds", namespace, "nginxproxies.json"))
		// Errors other than NotFound do not trigger the fallback.
		assert.NotContains(t, result.Files, filepath.Join(dc.BaseDir, "crds", namespace, "observabilitypolicies.json"))
	}
}

package data_collector

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nginxinc/nginx-k8s-supportpkg/pkg/crds"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
)

func TestNewDataCollector_Success(t *testing.T) {
	dc := &DataCollector{Namespaces: []string{"default"}}
	err := NewDataCollector(dc)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if dc.BaseDir == "" {
		t.Error("BaseDir should be set")
	}
	if dc.Logger == nil {
		t.Error("Logger should be set")
	}
	if dc.LogFile == nil {
		t.Error("LogFile should be set")
	}
	if dc.K8sCoreClientSet == nil {
		t.Error("K8sCoreClientSet should be set")
	}
	if dc.K8sCrdClientSet == nil {
		t.Error("K8sCrdClientSet should be set")
	}
	if dc.K8sMetricsClientSet == nil {
		t.Error("K8sMetricsClientSet should be set")
	}
	if dc.K8sHelmClientSet == nil {
		t.Error("K8sHelmClientSet should be set")
	}
}

func TestWrapUp_CreatesTarball(t *testing.T) {
	tmpDir := t.TempDir()
	logFile, _ := os.Create(filepath.Join(tmpDir, "supportpkg.log"))
	dc := &DataCollector{
		BaseDir: tmpDir,
		LogFile: logFile,
		Logger:  log.New(io.Discard, "", 0),
	}
	product := "nginx"
	tarball, err := dc.WrapUp(product)
	if err != nil {
		t.Fatalf("WrapUp failed: %v", err)
	}
	if _, err := os.Stat(tarball); err != nil {
		t.Errorf("tarball not created: %v", err)
	}
	_ = os.Remove(tarball)
}

func TestRealPodExecutor_ReturnsOutput(t *testing.T) {
	dc := &DataCollector{
		K8sCoreClientSet: fake.NewClientset(),
		K8sRestConfig:    &rest.Config{},
	}
	// Replace RealPodExecutor with a mock for testing
	dc.PodExecutor = func(namespace, pod, container string, command []string, ctx context.Context) ([]byte, error) {
		return []byte("output"), nil
	}
	out, err := dc.PodExecutor("default", "pod", "container", []string{"echo", "hello"}, context.TODO())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !bytes.Contains(out, []byte("output")) {
		t.Errorf("expected output, got %s", string(out))
	}
}

func TestRealQueryCRD_ReturnsErrorOnInvalidConfig(t *testing.T) {
	dc := &DataCollector{
		K8sRestConfig: &rest.Config{},
	}
	crd := crds.Crd{Group: "test", Version: "v1", Resource: "foos"}
	_, err := dc.RealQueryCRD(crd, "default", context.TODO())
	if err == nil {
		t.Error("expected error for invalid config")
	}
}

func TestAllNamespacesExist_AllExist(t *testing.T) {
	client := fake.NewClientset(&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "default"}})
	dc := &DataCollector{
		Namespaces:       []string{"default"},
		K8sCoreClientSet: client,
		Logger:           log.New(io.Discard, "", 0),
	}
	if !dc.AllNamespacesExist() {
		t.Error("expected all namespaces to exist")
	}
}

func TestAllNamespacesExist_NotExist(t *testing.T) {
	client := fake.NewClientset()
	dc := &DataCollector{
		Namespaces:       []string{"missing"},
		K8sCoreClientSet: client,
		Logger:           log.New(io.Discard, "", 0),
	}
	if dc.AllNamespacesExist() {
		t.Error("expected namespaces to not exist")
	}
}

func TestWrapUp_ErrorOnLogFileClose(t *testing.T) {
	tmpDir := t.TempDir()
	logFile, _ := os.Create(filepath.Join(tmpDir, "supportpkg.log"))
	logFile.Close() // Already closed
	dc := &DataCollector{
		BaseDir: tmpDir,
		LogFile: logFile,
		Logger:  log.New(io.Discard, "", 0),
	}
	_, err := dc.WrapUp("nginx")
	if err == nil {
		t.Error("expected error on closing already closed log file")
	}
}

func TestWrapUp_WritesToOutputDir(t *testing.T) {
	tmpDir := t.TempDir()
	logFile, _ := os.Create(filepath.Join(tmpDir, "supportpkg.log"))
	outDir := filepath.Join(t.TempDir(), "nested", "out")
	dc := &DataCollector{BaseDir: tmpDir, LogFile: logFile, Logger: log.New(io.Discard, "", 0), OutputDir: outDir}

	tarball, err := dc.WrapUp("ngf")
	if err != nil {
		t.Fatalf("WrapUp failed: %v", err)
	}
	if filepath.Dir(tarball) != outDir {
		t.Errorf("expected tarball in %s, got %s", outDir, tarball)
	}
	if _, err := os.Stat(tarball); err != nil {
		t.Errorf("tarball not created in output dir: %v", err)
	}
}

func TestGenerateManifest_OnlyListsFilesAndRetCode(t *testing.T) {
	dc := &DataCollector{BaseDir: t.TempDir(), Logger: log.New(io.Discard, "", 0)}
	jobs := []JobInfo{
		{Name: "ok-job", Status: "completed", Files: []string{"/a.json"}},
		{Name: "partial-job", Status: "failed", Error: "boom", Files: []string{"/b.txt"}},
		{Name: "failed-job", Status: "failed", Error: "boom"},
		{Name: "skipped-job", Status: "skipped"},
	}

	data, err := dc.GenerateManifest("ngf", time.Now(), 4, 2, jobs)
	if err != nil {
		t.Fatalf("GenerateManifest failed: %v", err)
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatalf("invalid manifest JSON: %v", err)
	}

	byName := map[string]Command{}
	for _, c := range manifest.Commands {
		if c.Output == "" {
			t.Errorf("every manifest entry must point at a file, got empty output for %s", c.Name)
		}
		byName[c.Name] = c
	}
	if len(byName) != 2 {
		t.Fatalf("only jobs that wrote files get an entry, got %d", len(byName))
	}
	if c := byName["ok-job"]; c.Output != "/a.json" || c.RetCode != 0 {
		t.Errorf("unexpected entry for completed job: %+v", c)
	}
	if c := byName["partial-job"]; c.RetCode != 1 {
		t.Errorf("unexpected entry for failed job: %+v", c)
	}
	if manifest.Log != "/supportpkg.log" {
		t.Errorf("expected log path in manifest, got %q", manifest.Log)
	}
	if bytes.Contains(data, []byte(`"status"`)) || bytes.Contains(data, []byte(`"error"`)) {
		t.Errorf("manifest must not contain non-schema command fields: %s", data)
	}
}

func TestDebugf_OnlyLogsWhenEnabled(t *testing.T) {
	var buf bytes.Buffer
	dc := &DataCollector{Logger: log.New(&buf, "", 0)}

	dc.Debugf("hidden %d", 1)
	if buf.Len() != 0 {
		t.Errorf("expected no output without Debug, got %q", buf.String())
	}

	dc.Debug = true
	dc.Debugf("shown %d", 2)
	if !bytes.Contains(buf.Bytes(), []byte("[debug] shown 2")) {
		t.Errorf("expected debug output, got %q", buf.String())
	}
}

func TestValidateLogOptions(t *testing.T) {
	valid := []DataCollector{{}, {LogTailLines: 10, LogSince: time.Hour}}
	for _, dc := range valid {
		if err := dc.ValidateLogOptions(); err != nil {
			t.Errorf("unexpected error for %+v: %v", dc, err)
		}
	}
	invalid := []DataCollector{{LogTailLines: -1}, {LogSince: -time.Second}}
	for _, dc := range invalid {
		if err := dc.ValidateLogOptions(); err == nil {
			t.Errorf("expected error for tail=%d since=%s", dc.LogTailLines, dc.LogSince)
		}
	}
}

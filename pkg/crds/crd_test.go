package crds

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestGetNICCRDList(t *testing.T) {
	crdList := GetNICCRDList()
	assert.NotEmpty(t, crdList)

	foundSignatures := false
	for _, crd := range crdList {
		if crd.Resource == "apsignatures" && crd.Group == "appprotect.f5.com" {
			foundSignatures = true
			break
		}
	}
	assert.True(t, foundSignatures, "GetNICCRDList should include apsignatures")
}

func TestGetPLMCRDList(t *testing.T) {
	crdList := GetPLMCRDList()
	assert.NotEmpty(t, crdList)

	expectedResources := map[string]string{
		"aplogconfs":   "appprotect.f5.com",
		"appolicies":   "appprotect.f5.com",
		"apusersigs":   "appprotect.f5.com",
		"apsignatures": "appprotect.f5.com",
		"seaweedfses":  "seaweedfs.com",
	}

	for res, group := range expectedResources {
		found := false
		for _, crd := range crdList {
			if crd.Resource == res && crd.Group == group {
				found = true
				break
			}
		}
		assert.True(t, found, "GetPLMCRDList should include "+res)
	}
}

func TestGetNGFCRDList(t *testing.T) {
	crdList := GetNGFCRDList()

	byResource := map[string]Crd{}
	for _, crd := range crdList {
		_, duplicate := byResource[crd.Group+"/"+crd.Resource]
		assert.False(t, duplicate, "duplicate entry for %s.%s", crd.Resource, crd.Group)
		byResource[crd.Group+"/"+crd.Resource] = crd
	}

	// NginxProxy and ObservabilityPolicy are served as v1alpha2 by the NGF chart.
	assert.Equal(t, "v1alpha2", byResource["gateway.nginx.org/nginxproxies"].Version)
	assert.Equal(t, "v1alpha2", byResource["gateway.nginx.org/observabilitypolicies"].Version)
	// NGF 1.x only serves v1alpha1 for NginxProxy.
	assert.Equal(t, "v1alpha1", byResource["gateway.nginx.org/nginxproxies"].FallbackVersion)
	assert.Equal(t, "v1alpha1", byResource["gateway.nginx.org/nginxgateways"].Version)

	for _, resource := range []string{"gateways", "httproutes", "grpcroutes", "gatewayclasses"} {
		crd, ok := byResource["gateway.networking.k8s.io/"+resource]
		assert.True(t, ok, "GetNGFCRDList should include Gateway API %s", resource)
		assert.Equal(t, "v1", crd.Version)
	}
	assert.True(t, byResource["gateway.networking.k8s.io/gatewayclasses"].ClusterScoped)
	assert.False(t, byResource["gateway.networking.k8s.io/gateways"].ClusterScoped)
}

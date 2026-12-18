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

package crds

type Crd struct {
	Resource string
	Group    string
	Version  string
	// FallbackVersion is queried when the cluster does not serve Version. It is optional.
	FallbackVersion string
	ClusterScoped   bool
}

func GetNICCRDList() []Crd {
	crdList := []Crd{
		{
			Resource: "apdoslogconfs",
			Group:    "appprotectdos.f5.com",
			Version:  "v1beta1",
		},
		{
			Resource: "apdospolicies",
			Group:    "appprotectdos.f5.com",
			Version:  "v1beta1",
		},
		{
			Resource: "dosprotectedresources",
			Group:    "appprotectdos.f5.com",
			Version:  "v1beta1",
		},
		{
			Resource: "aplogconfs",
			Group:    "appprotect.f5.com",
			Version:  "v1beta1",
		},
		{
			Resource: "appolicies",
			Group:    "appprotect.f5.com",
			Version:  "v1beta1",
		},
		{
			Resource: "apusersigs",
			Group:    "appprotect.f5.com",
			Version:  "v1beta1",
		},
		{
			Resource: "apsignatures",
			Group:    "appprotect.f5.com",
			Version:  "v1beta1",
		},
		{
			Resource: "globalconfigurations",
			Group:    "k8s.nginx.org",
			Version:  "v1",
		},
		{
			Resource: "policies",
			Group:    "k8s.nginx.org",
			Version:  "v1",
		},
		{
			Resource: "transportservers",
			Group:    "k8s.nginx.org",
			Version:  "v1",
		},
		{
			Resource: "virtualserverroutes",
			Group:    "k8s.nginx.org",
			Version:  "v1",
		},
		{
			Resource: "virtualservers",
			Group:    "k8s.nginx.org",
			Version:  "v1",
		},
	}
	return crdList
}

// GetNGFCRDList returns the NGF resources collected by the ngf product: the gateway.nginx.org CRDs shipped
// with the NGF chart and the Gateway API resources NGF reconciles. Resources that are not installed in the
// cluster (for example CRDs added in newer NGF versions) are skipped at collection time. NginxProxy and
// ObservabilityPolicy are v1alpha2 in current NGF releases and fall back to v1alpha1 for NGF 1.x.
func GetNGFCRDList() []Crd {
	crdList := []Crd{
		{Resource: "accesspolicies", Group: "gateway.nginx.org", Version: "v1alpha1"},
		{Resource: "authenticationfilters", Group: "gateway.nginx.org", Version: "v1alpha1"},
		{Resource: "clientsettingspolicies", Group: "gateway.nginx.org", Version: "v1alpha1"},
		{Resource: "externalloadbalancers", Group: "gateway.nginx.org", Version: "v1alpha1"},
		{Resource: "nginxgateways", Group: "gateway.nginx.org", Version: "v1alpha1"},
		{Resource: "nginxproxies", Group: "gateway.nginx.org", Version: "v1alpha2", FallbackVersion: "v1alpha1"},
		{Resource: "observabilitypolicies", Group: "gateway.nginx.org", Version: "v1alpha2", FallbackVersion: "v1alpha1"},
		{Resource: "payloadprocessors", Group: "gateway.nginx.org", Version: "v1alpha1"},
		{Resource: "proxysettingspolicies", Group: "gateway.nginx.org", Version: "v1alpha1"},
		{Resource: "ratelimitpolicies", Group: "gateway.nginx.org", Version: "v1alpha1"},
		{Resource: "snippetsfilters", Group: "gateway.nginx.org", Version: "v1alpha1"},
		{Resource: "snippetspolicies", Group: "gateway.nginx.org", Version: "v1alpha1"},
		{Resource: "upstreamsettingspolicies", Group: "gateway.nginx.org", Version: "v1alpha1"},
		{Resource: "wafpolicies", Group: "gateway.nginx.org", Version: "v1alpha1"},
		{Resource: "gatewayclasses", Group: "gateway.networking.k8s.io", Version: "v1", ClusterScoped: true},
		{Resource: "gateways", Group: "gateway.networking.k8s.io", Version: "v1"},
		{Resource: "httproutes", Group: "gateway.networking.k8s.io", Version: "v1"},
		{Resource: "grpcroutes", Group: "gateway.networking.k8s.io", Version: "v1"},
	}
	return crdList
}

func GetPLMCRDList() []Crd {
	crdList := []Crd{
		{
			Resource: "aplogconfs",
			Group:    "appprotect.f5.com",
			Version:  "v1beta1",
		},
		{
			Resource: "appolicies",
			Group:    "appprotect.f5.com",
			Version:  "v1beta1",
		},
		{
			Resource: "apusersigs",
			Group:    "appprotect.f5.com",
			Version:  "v1beta1",
		},
		{
			Resource: "apsignatures",
			Group:    "appprotect.f5.com",
			Version:  "v1beta1",
		},
		{
			Resource: "seaweedfses",
			Group:    "seaweedfs.com",
			Version:  "v1",
		},
	}
	return crdList
}

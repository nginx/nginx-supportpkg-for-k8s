[![OpenSSFScorecard](https://api.securityscorecards.dev/projects/github.com/nginxinc/nginx-supportpkg-for-k8s/badge)](https://scorecard.dev/viewer/?uri=github.com/nginxinc/nginx-supportpkg-for-k8s)
[![FOSSA Status](https://app.fossa.com/api/projects/custom%2B5618%2Fgithub.com%2Fnginxinc%2Fnginx-supportpkg-for-k8s.svg?type=shield)](https://app.fossa.com/projects/custom%2B5618%2Fgithub.com%2Fnginxinc%2Fnginx-supportpkg-for-k8s?ref=badge_shield)
[![Go Report Card](https://goreportcard.com/badge/github.com/nginxinc/nginx-supportpkg-for-k8s)](https://goreportcard.com/report/github.com/nginxinc/nginx-supportpkg-for-k8s)
![GitHub go.mod Go version](https://img.shields.io/github/go-mod/go-version/nginxinc/nginx-supportpkg-for-k8s?logo=go)
[![Project Status: Active – The project has reached a stable, usable state and is being actively developed.](https://www.repostatus.org/badges/latest/active.svg)](https://www.repostatus.org/#active)


# nginx-supportpkg-for-k8s

A kubectl plugin designed to collect diagnostics information on any NGINX product running on k8s. 

## Supported products

Currently, [NIC](https://github.com/nginxinc/kubernetes-ingress), [NGF](https://github.com/nginxinc/nginx-gateway-fabric) and [NGINX (OSS/NPLUS) in containers](https://github.com/nginx/nginx) are the supported products.

## Features

Depending on the product, the plugin might collect some or all of the following global and namespace-specific information:

- k8s version, nodes information and CRDs
- pods logs (current logs, plus the previous logs of containers that have restarted)
- list of pods, events, configmaps, services, deployments, statefulsets, replicasets and leases
- k8s metrics
- helm deployments
- `nginx -T` output from NGINX pods

### What is not collected

The plugin DOES NOT collect:

- Kubernetes Secrets (secret names and file paths can still appear in other output, for example in `nginx -T`, pod specs and the NGINX Agent config)
- core dumps
- the contents of NGINX certificate and key files, njs or Lua scripts, or files outside of those listed above
- host-level information such as `ps`, `lsof` or `vmstat` output

The package is only partly redacted. For NGF, text collected from pods (`nginx -T`, `nginx -V`, agent config), the Gateway API and `gateway.nginx.org` objects (including snippets and filters) and pod state is passed through a best-effort filter that replaces URL credentials, bearer and basic tokens, JWTs, literal values of credential-like headers and variables (for example `proxy_set_header Authorization ...`) and `password`, `secret`, `token`, `api key` pairs with `<redacted>`. The filter does not guarantee that nothing sensitive remains, and it is not applied to other collected data such as pod logs, pod and deployment specs, ConfigMaps and events. The package still contains pod, namespace and node names, internal IP addresses and cluster IDs. Review it before attaching it to a public issue. The package file is created with `0600` permissions.

NGINX Plus API keyval zones are not collected, because they hold runtime data that can include tokens.

Only pods that are controlled by a workload (a Deployment, ReplicaSet, DaemonSet or StatefulSet) and carry the Gateway label are treated as NGF data plane pods. Output from namespaces you do not control should be treated as untrusted.

### Required permissions

The user running the plugin needs `get`/`list` on the resources above in the selected namespaces and cluster-wide for nodes, CRDs, ClusterRoles and ClusterRoleBindings, `get` on `pods/log`, and `create` on `pods/exec` for the products that run commands in pods (NGF, NIC, NGINX and NIM).

## Prerequisites
* Install [krew](https://krew.sigs.k8s.io), the plugin manager for kubectl command-line tool, from the [official pages](https://krew.sigs.k8s.io/docs/user-guide/setup/install/)
* Run `kubectl krew` to check the installation
* Run through some of the examples in krew's [quickstart guide](https://krew.sigs.k8s.io/docs/user-guide/quickstart/)

## Installation

### Install from krew
The `nginx-supportpkg` plugin can be found in the list of kubectl plugins distributed on the centralized [krew-index](https://sigs.k8s.io/krew-index).

To install `nginx-supportpkg` plugin on your machine:
* Run `kubectl krew install nginx-supportpkg`


### Building from source
Clone the repo and run `make install`. This will build the binary and copy it on `/usr/local/bin/`.

Verify that the plugin is properly found by `kubectl`:

```
$ kubectl plugin list
The following compatible plugins are available:

/usr/local/bin/kubectl-nginx_supportpkg
```

### Downloading the binary

Navigate to the [releases](https://github.com/nginxinc/nginx-supportpkg-for-k8s/releases) section and download the asset for your operating system and architecture from the most recent version. 

Decompress the tarball and copy the binary somewhere in your `$PATH`. Make sure it is recognized by `kubectl`:

```
$ kubectl plugin list
The following compatible plugins are available:

/path/to/plugin/kubectl-nginx_supportpkg
```

## Usage

The plugin is invoked via `kubectl nginx-supportpkg` and has two required flags:

* `-n` or `--namespace` indicates the namespace(s) where the product is running.
* `-p` or `--product` indicates the product to collect information from.

Optional flags:

* `-u` or `--upload-to-ihealth` uploads the generated support package directly to F5 iHealth.
* `-d` or `--exclude-db-data` excludes database data from collection (NIM only).
* `-t` or `--exclude-time-series-data` excludes time series data from collection (NIM only).
* `--exclude-agent-configs` skips collecting `/etc/nginx-agent/nginx-agent.conf` from NGF data plane pods (NGF only).
* `--exclude-api-stats` skips collecting NGINX Plus API output from NGF data plane pods (NGF only).
* `--output-dir` writes the support package to the given directory instead of the current directory.
* `--tail` limits each container log to the last N lines (default: all lines). Negative values are rejected.
* `--since` limits each container log to the given duration, for example `--since 1h` (default: all). Durations under one second are rounded up to one second, and negative values are rejected.
* `--debug` enables verbose `[debug]` log lines for pod logs, pod execs and CRD queries. They are written to `supportpkg.log` in the package and to stderr.

For `-p ngf`, the NGF version is taken from the control plane image tag, and `nginx -T`, `nginx -V`, the agent config, and NGINX Plus API output (when available) are collected from data plane pods. Data plane pods are discovered by the `gateway.networking.k8s.io/gateway-name` label, so pass the namespace of each Gateway with `-n`. The NGINX Agent logs to stdout in NGF, so its output is in the pod logs. The NGF job list also collects:

- `pod-state/<namespace>/<pod>.json`: phase, conditions, restart counts, current and last termination state of every container (including init containers) of the NGF control plane and data plane pods
- `crds/<namespace>/*.json`: the `gateway.nginx.org` resources (NginxProxy, NginxGateway, policies, filters) and the Gateway, HTTPRoute and GRPCRoute objects, including their `status`
- `crds/cluster/gatewayclasses.json`: the cluster-scoped GatewayClass objects

Resources whose CRD is not installed in the cluster are skipped and noted in `supportpkg.log`.

`manifest.json` lists every collected file with the job that produced it, and points to `supportpkg.log`. Job status and errors, including skipped jobs and jobs that wrote no files, are only recorded in `supportpkg.log`.

### Basic Usage

```
$ kubectl nginx-supportpkg -n default -n nginx-ingress-0 -p nic
Running job pod-list... OK
Running job collect-pods-logs... OK
Running job events-list... OK
Running job configmap-list... OK
Running job service-list... OK
Running job deployment-list... OK
Running job statefulset-list... OK
Running job replicaset-list... OK
Running job lease-list... OK
Running job k8s-version... OK
Running job crd-info... OK
Running job nodes-info... OK
Running job metrics-information... OK
Running job helm-info... OK
Running job helm-deployments... OK
Supportpkg successfully generated: nic-supportpkg-1711384966.tar.gz
```

### Upload to F5 iHealth

You can automatically upload the generated support package to F5 iHealth for analysis:

```
$ kubectl nginx-supportpkg -n nginx-ingress -p nic -u
Attempting to use iHealth Client ID from environment variable
Attempting to use iHealth Client Secret from environment variable
Enter iHealth Client ID: your-client-id
Enter iHealth Client Secret: [hidden]
Running job pod-list... OK
...
Supportpkg successfully generated: nic-supportpkg-1711384966.tar.gz
Uploading support package to iHealth...
Successfully uploaded nic-supportpkg-1711384966.tar.gz to iHealth.
File Name: nic-supportpkg-1711384966.tar.gz
Processing Status: NEW
iHealth Link: https://ihealth2.f5.com/qkview-analyzer/api/...
```

#### iHealth Authentication

For iHealth uploads, you need F5 iHealth API credentials. You can provide them in two ways:

**Environment Variables (Recommended):**
```bash
export IHEALTH_CLIENT_ID="your-client-id"
export IHEALTH_CLIENT_SECRET="your-client-secret"
kubectl nginx-supportpkg -n nginx-ingress -p nic -u
```

**Interactive Prompts:**
If environment variables are not set, the tool will prompt you to enter your credentials interactively. The Client Secret input is hidden for security.

> **Note:** You can obtain iHealth API credentials from the F5 Customer Portal under your account settings. For detailed instructions, see the [F5 Knowledge Article K000130498](https://my.f5.com/manage/s/article/K000130498).  

## The nginx-utils Package
Please refer to its dedicated [README](/nginx-utils/README.md).
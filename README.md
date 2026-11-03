# Installer

A controller manage helm charts and kustomize in kubernetes operator way.

## Features

- **Helm / Kustomize / Template** three deployment modes via `Instance` CR
- **Post-rendering pipeline**: namespace enforcement, native resource membership, opt-in extensions, pause control, lifecycle strategies, dashboard resources
- **Permission control**: cluster-scoped and cross-namespace resources are denied by default; allow per namespace via startup flag `--allow-cluster-scoped-namespaces` or annotation `apps.xiaoshiai.cn/allow-cluster-scoped: "true"`
- **Common metadata extension**: explicitly injects `values.global.commonLabels` and `values.global.commonAnnotations` into resources and Pod templates; the runtime `app.kubernetes.io/instance` label remains owned by the Application/Chart contract
- **Raw manifest extension**: append YAML or JSON Kubernetes objects through ordered `RawManifest` extensions; generated objects pass through the same namespace, installation membership, and pause enforcement
- **Dependency management**: `spec.dependencies` gates execution of a new Instance generation; unmet prerequisites project `Waiting`, dependency Instance updates wake dependents whose current generation has not installed successfully, and a periodic retry prevents lost events from blocking forever; later dependency health changes do not affect an already installed generation
- **Values from external sources**: reference ConfigMap / Secret via `spec.valuesFrom`
- **Immutable source artifacts**: install source data from a same-namespace immutable Secret with SHA-256 verification
- **Scale, pause, and resume**: `spec.replicas` is exposed through the Kubernetes scale subresource and injected as `values.global.replicas`; scale status reports the current non-terminal Pods carrying the Application/Chart-provided instance label plus the optional `app.kubernetes.io/scale-pod-selector` annotation; the independent `values.global.paused` control pauses Deployment, StatefulSet, Job, CronJob, and DaemonSet while leaving Helm hook resources unchanged; release operations with `global.paused` skip hook execution, and hooks deferred during a pause run on the resume upgrade
- **Workload status tracking**: endpoints, states, and summary are computed from managed resources with CEL expressions supplied through `Instance` annotations; NodePort endpoints preserve the original `{NodeIP}` template in `url` and publish concrete addresses in `urls` from Ready Nodes that opt in with `cloud.xiaoshiai.cn/expose-node-host=<host>`, `cloud.xiaoshiai.cn/expose-node-ip=true`, or both
- **Lifecycle strategies**: per-resource upgrade `Retain` / `Recreate` and remove `Retain`

## Installation

```sh
kubectl create namespace rune-system
kubectl apply -f install.yaml
```

## Example

Install a Helm chart from an immutable Secret delivered by Apps:

```yaml
apiVersion: apps.xiaoshiai.cn/v1
kind: Instance
metadata:
  name: my-nginx
spec:
  kind: helm
  artifact:
    secretRef:
      name: my-nginx-10.2.1
      key: chart.tgz
    digest: sha256:<chart.tgz-sha256> # optional
  values:
    ingress:
      enabled: true
```

The referenced Secret must be in the Instance namespace and set
`immutable: true`; its Kubernetes Secret type is not restricted. The digest in
the Instance and the `apps.xiaoshiai.cn/content-digest` annotation are optional;
when present, each is verified against the selected Secret data. `secretRef.key`
may select any non-empty data key. When both `artifact` and `url` are present,
the Artifact source takes precedence and URL-related settings are ignored. The
selected installer validates the data format; the Secret type itself does not
imply a format. Use a descriptive key such as `chart.tgz` or `bundle.tgz`.

Legacy URL-based sources remain supported:

```sh
cat <<EOF | kubectl apply -f -
apiVersion: apps.xiaoshiai.cn/v1
kind: Instance
metadata:
  name: my-nginx # helm release name
spec:
  kind: helm
  url: oci://registry-1.docker.io/bitnamicharts/nginx
  version: 10.2.1
  values: # helm chart values
    ingress:
      enabled: true
EOF
```

URL sources support bearer tokens and basic authentication. A bearer token
takes precedence when both forms are configured:

```yaml
spec:
  auth:
    token: example-token
```

Credentials may also come from `auth.secretRef`. Opaque and BasicAuth Secrets
use the `token`, `username`, and `password` keys; Docker config Secrets resolve
registry/identity tokens or username and password for the source registry.

TLS certificates are verified by default for every HTTPS URL source, including
Git, archive, Helm repository, and OCI downloads. Add a private CA from a Secret when the source uses a
certificate that is not trusted by the system roots:

```yaml
spec:
  kind: helm
  url: oci://registry.example.com/charts/my-chart
  tls:
    secretRef:
      name: source-ca
```

The referenced Secret must be in the Instance namespace. It may contain
`ca.crt` with CA certificates and, when client certificate authentication is
required, both `tls.crt` and `tls.key`. A standard TLS Secret containing only
`tls.crt` and `tls.key` is also accepted; when `ca.crt` is absent, `tls.crt` is
trusted for that source. As a last resort, a trusted repository can explicitly
disable certificate verification:

```yaml
spec:
  kind: kustomize
  url: https://source.example.com/app.tgz
  tls:
    insecureSkipVerify: true
```

Skipping certificate verification weakens transport security and should only be
used when the source is otherwise trusted.

Append additional resources with an ordered `RawManifest` extension:

```yaml
spec:
  extensions:
    - name: default-network-policy
      kind: RawManifest
      params:
        manifest: |
          apiVersion: networking.k8s.io/v1
          kind: NetworkPolicy
          metadata:
            name: default-deny
          spec:
            podSelector: {}
            policyTypes: [Ingress, Egress]
```

The `manifest` parameter accepts a multi-document YAML or JSON stream. Extension
entries execute in declaration order; their final objects then receive the
instance namespace, installation-mode ownership metadata, and pause handling.
For Kustomize and Template Instances, direct resources receive
`apps.xiaoshiai.cn/instance-name` and
`apps.xiaoshiai.cn/instance-namespace` annotations. Helm resources retain
Helm's release metadata. Neither path derives metadata for Pod templates. The
native membership annotations are reserved; a rendered resource that names a
different Instance is rejected before installation.

Check the status of the helm instance

```sh
$ kubectl get instances.apps.xiaoshiai.cn
NAME       STATUS      NAMESPACE   VERSION   UPGRADETIMESTAMP   AGE
my-nginx   Installed   default     10.2.1    2s                 2s
```

`status.phase` reports `ScaledToZero` when at least one observed workload
component is scaled to zero and every other component is also scaled to zero
or has completed. A running component keeps a partially scaled-down Instance
`Healthy`; failure and progress states take precedence. Explicit pause reports
`Paused` independently. `ScaledToZero` retains `Ready=True` as a stable state,
but does not imply that the application is serving requests. Component details
remain available in `status.states`.

## Metrics

Installer serves Prometheus metrics on `/metrics` at
`installer.metrics.service.port` (default `9100`) and health probes on
`/healthz` and `/readyz` at `installer.containerPorts.probe` (default `8080`).
The chart passes both ports to the process and uses the same values for
container ports and probes. Override other flags through `installer.extraArgs`.

The chart always creates a `<release>-metrics` Service on the configured
metrics port. To create a Prometheus Operator ServiceMonitor, set
`installer.metrics.serviceMonitor.enabled=true`; it defaults to `false` because
the CRD is not available in every cluster. Without it, add scrape annotations
through `commonAnnotations`, or use an external ServiceMonitor.

Instance metrics mirror `Instance.status`:

| Metric | Labels | Description |
| --- | --- | --- |
| `installer_instance_status_phase` | `namespace`, `instance`, `phase` | Current phase, with value `1`. Empty phase is reported as `Unknown`. |
| `installer_instance_status_ready` | `namespace`, `instance` | `1` when the `Ready` condition is true, `0` otherwise. The series is absent until the condition is observed. |
| `installer_instance_status_replicas` | `namespace`, `instance` | Number of non-terminal Pods observed for the Instance. |
| `installer_instance_info` | `namespace`, `instance`, `kind`, `chart`, `version`, `app_version` | Instance metadata, with value `1`. |

Example queries:

```promql
sum by (phase) (installer_instance_status_phase)
installer_instance_status_ready == 0
```

Status metrics are collected from a shared Instance informer snapshot; scraping
does not call the API server, wait for cache sync, or depend on leader election.

## Contributing

Contributions are welcome! Please open issues and submit pull requests for any features, bug fixes, or improvements.
Architecture, ownership, and durable invariants are documented in [DESIGN.md](DESIGN.md).

## License

[License](License)

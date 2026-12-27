# kubectl-netdoctor

`kubectl` plugin that checks Services, Endpoints, Ingresses, Pods, and PVCs for broken networking and workload states.

```text
$ kubectl netdoctor -n payments
KIND                   NAMESPACE  NAME                            SEVERITY  REASON            MESSAGE
PersistentVolumeClaim  payments   ledger-wal                      warning   PVCPending        PersistentVolumeClaim is stuck in Pending phase
Pod                    payments   settlement-worker-6f8b9c-x2k9p  error     OOMKilled         container "worker" last terminated with OOMKilled (restarts: 4)
Service                payments   checkout-api                    error     NoReadyEndpoints  ClusterIP service has 0 ready addresses (2 not-ready)

Summary: checked 6 services, 2 ingresses, 14 pods, 3 pvcs | issues: 3 (2 errors, 1 warnings)
```

## Checks

- Services (`ClusterIP`, `NodePort`, `LoadBalancer`): flags 0 ready addresses in the matching `Endpoints` object. Skips `ExternalName` and headless (`clusterIP: None`) services.
- Ingresses: flags `defaultBackend` and HTTP path backends referencing a missing Service or a port name/number the Service does not expose.
- Pods: flags init or app containers in `CrashLoopBackOff`, `ImagePullBackOff`, or `ErrImagePull`, containers terminated with `OOMKilled`, and non-`Succeeded` pods with `Ready=False`.
- PersistentVolumeClaims: flags claims stuck in `Pending`.

## Install

With Go 1.24+:

```sh
go install github.com/ahmed-i-badawi/kubectl-netdoctor/cmd/kubectl-netdoctor@latest
```

From a local checkout using `make`:

```sh
make build
sudo install -m 0755 kubectl-netdoctor /usr/local/bin/kubectl-netdoctor
```

Via Krew using the included manifest in [`krew/netdoctor.yaml`](krew/netdoctor.yaml):

```sh
kubectl krew install --manifest=krew/netdoctor.yaml
```

## Flags

| Flag | Default | Description |
| --- | --- | --- |
| `-n`, `--namespace` | `""` | Namespace to inspect |
| `-A`, `--all-namespaces` | `false` | Inspect all namespaces |
| `--input-dir` | `""` | Read offline JSON dumps (`kubectl get <res> -o json`) instead of calling `kubectl` |
| `--format` | `table` | Output format: `table` or `json` |
| `--min-severity` | `warning` | Minimum severity to report: `warning` or `error` |
| `--only-kind` | `""` | Comma-separated resource kinds to check: `service`, `ingress`, `pod`, `pvc` |
| `--fix-hints` | `false` | Print concrete `kubectl describe`/`logs`/`get events` remediation commands per issue |
| `--html-report` | `""` | Write a self-contained dark-mode single-file HTML health dashboard to path |
| `--fail-on-issues` | `false` | Exit 1 when any issue is found |
| `--version` | `false` | Print version and exit |

Offline mode example:

```sh
kubectl get svc,ep,ing,po,pvc -n payments -o json
# or per-resource files: services.json, endpoints.json, ingresses.json, pods.json, persistentvolumeclaims.json
kubectl netdoctor --input-dir ./fixtures --format=json
```

Filter checks to specific resource kinds with `--only-kind`:

```sh
kubectl netdoctor -n payments --only-kind=service,ingress
```

Include copy-paste remediation commands and export a standalone dark-mode HTML dashboard:

```sh
kubectl netdoctor -n payments --fix-hints --html-report ./netdoctor-report.html
```

## Limitations

- Shells out to `kubectl` in the active kubeconfig context rather than talking to the Kubernetes API directly. Clusters without `kubectl` in `PATH` or without read access to `services`, `endpoints`, `ingresses`, `pods`, and `persistentvolumeclaims` will fail.
- Reads v1 `Endpoints` rather than `EndpointSlice`. Clusters or services that only populate `EndpointSlice` without mirrored `Endpoints` objects will report 0 ready addresses.
- Ingress checks match `networking.k8s.io/v1` and legacy `v1beta1` `serviceName`/`servicePort` fields within the same namespace; cross-namespace or custom resource backends are not resolved.

## License

MIT. See [LICENSE](LICENSE).

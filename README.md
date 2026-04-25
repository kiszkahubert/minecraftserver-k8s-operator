# Minecraft server operator
Kubernetes operator to create minecraft server on cluster using single YAML file. Automatically calculates RAM for JVM heap size. Supports vanilla servers, Forge modpacks and individual mods. Built with Kubebuilder

## Requirements

- Kubernetes cluster (1.24+)
- `kubectl` 
- A `StorageClass` that supports `ReadWriteOnce` PVCs
## Installation

```bash
kubectl apply -f https://raw.githubusercontent.com/kiszkahubert/minecraftserver-k8s-operator/master/install.yaml
```

## Usage
Create a `MinecraftServer` resource:
```
apiVersion: apps.kiszka.local/v1alpha1
kind: MinecraftServer
metadata:
  name: my-server
spec:
  memory: "4Gi"
  cpu: "2"
  serverProperties:
    VERSION: "1.20.4"
    MOTD: "My Minecraft Server"
    MAX_PLAYERS: "10"
    DIFFICULTY: "normal"
```

```bash
kubectl apply -f server.yaml
kubectl get minecraftservers
```
Once the state shows `Running`, connect to the server via the NodePort service
```bash
kubectl get svc my-server-svc
```

## Spec Reference

| Field | Type | Required | Description |
|---|---|----------|---|
| `memory` | string | Yes      | Memory limit for the pod (e.g. `2Gi`, `4Gi`). JVM heap is calculated automatically as `limit - 512Mi`. |
| `cpu` | string | Yes      | CPU limit for the pod (e.g. `1`, `2`). |
| `modsEnabled` | bool | No       | Enables mod support. Required when using `modpackUrl` or `additionalMods`. Default: `false`. |
| `modpackUrl` | string | No       | URL to a `.zip` modpack to download and install. |
| `additionalMods` | []string | No       | List of URLs to individual mod files. Can be combined with `modpackUrl`. |
| `serverProperties` | map[string]string | No       | Key-value pairs passed as environment variables to the server container. See [itzg/minecraft-server docs](https://docker-minecraft-server.readthedocs.io/en/latest/variables/) for the full list. |

## Uninstall

Deleting a `MinecraftServer` resource will trigger a graceful `save-all` via RCON before the pod is terminated.

```bash
kubectl delete minecraftserver my-server
kubectl delete -f https://raw.githubusercontent.com/kiszkahubert/minecraftserver-k8s-operator/master/install.yaml
```
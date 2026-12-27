# DbConfigSync Operator

[![License: BSD-3-Clause](https://img.shields.io/badge/License-BSD%203--Clause-blue.svg)](https://opensource.org/licenses/BSD-3-Clause)
[![Go Report Card](https://goreportcard.com/badge/github.com/nkokkalis/dbconfigsync-operator)](https://goreportcard.com/report/github.com/nkokkalis/dbconfigsync-operator)

DbConfigSync Operator is a Kubernetes operator written in Go. It reads configuration values from PostgreSQL, MySQL, Redis, and MongoDB, optionally transforms them, and writes them to a Kubernetes ConfigMap or Secret. It polls the databases every 5 seconds, or less often if you set `refreshInterval`.

If you also run Stakater Reloader, it can restart client pods when the values change. If you run Emberstack Reflector, the operator can annotate the generated resource so that Reflector copies it to other namespaces.

---

## Key Features

- **Multiple Sources**: One resource can merge values from several PostgreSQL, MySQL, Redis, and MongoDB sources.
- **Dynamic Column Mapping**: Scans arbitrary database tables natively. No strict key/value schema required.
- **Explicit Key Renaming (keyMapping)**: Map database column names to custom environment variable names.
- **Transformations**:
  - **Go Templates**: Construct connection strings, endpoints, or composite keys (e.g. DATABASE_URL).
  - **Joins**: Merge explicit keys or filter keys matching a regex pattern (e.g., cluster endpoints).
  - **Base64 and JSON path**: Encode or decode a value, or extract a field from a JSON value.
- **Credentials from Secrets**: Reads each connection URI from a Kubernetes Secret (`connectionSecretRef`).
- **Works with**:
  - **Emberstack Reflector**: Annotates generated resources for multi-namespace mirroring.
  - **Stakater Reloader**: Restarts annotated deployments when the generated resource changes.
- **Local Dry-Run Simulator**: Runs locally as a standalone OS process—generating .env files and managing simulated microservices—without requiring a Kubernetes cluster.

---

## Architecture

```
                    +------------------------+
                    |   Databases            |
                    | (Postgres / MySQL /    |
                    |  Redis / MongoDB)      |
                    +-----------+------------+
                                |
                                | Query / Fetch
                                v
                    +------------------------+
                    |  DbConfigSync Operator |
                    +-----------+------------+
                                |
                                | Reconcile / Transform
                                v
                    +------------------------+
                    | Kubernetes ConfigMap / |
                    |       Secret           |
                    +-----------+------------+
                                |
        +-----------------------+-----------------------+
        | (Emberstack Reflector)                        | (Stakater Reloader)
        v                                               v
+------------------+                            +------------------+
| App Namespace A  |                            | Pod Rolling      |
| App Namespace B  |                            | Restart Trigger  |
+------------------+                            +------------------+
```

---

## Getting Started

### Prerequisites

- Kubernetes 1.20+ (kind and minikube work)
- Helm 3.8+
- Go 1.26.3+ (only to build from source or run local mode)

### Installation via Helm

The chart is published as an OCI artifact on GitHub Container Registry, so there is no `helm repo add` step.

```bash
helm install dbconfigsync-operator oci://ghcr.io/nkokkalis/helm/dbconfigsync-operator \
  --version 1.3.1 \
  --namespace operator-system \
  --create-namespace
```

The operator watches one namespace, `operator-system` by default. To watch another one, set `operator.watchNamespace`:

```bash
helm install dbconfigsync-operator oci://ghcr.io/nkokkalis/helm/dbconfigsync-operator \
  --version 1.3.1 \
  --namespace my-namespace \
  --create-namespace \
  --set operator.watchNamespace=my-namespace
```

---

## Database Credentials

A connection URI contains a password, so keep it in a Secret and not in the custom resource. Create the Secret in the watched namespace. Replace the placeholders, and URL-encode any special characters in passwords. If your Redis server supports TLS, use `rediss://` instead of `redis://`:

```bash
kubectl create secret generic db-credentials \
  --namespace operator-system \
  --from-literal=postgres-uri='postgres://<user>:<password>@<host>:5432/<database>?sslmode=require' \
  --from-literal=redis-uri='redis://:<password>@<host>:6379/0'
```

Then point each database source at a key in that Secret:

```yaml
connectionSecretRef:
  name: db-credentials
  key: postgres-uri
  # namespace: other-namespace   # defaults to the watched namespace
```

The CRD also accepts an inline `connectionUri`. Use it only for URIs without credentials, or for local testing. If both are set, `connectionSecretRef` wins.

The operator's ClusterRole can read Secrets in every namespace, and `connectionSecretRef.namespace` can point to any of them. Give permission to create `DbConfigSync` resources only to people who may use those Secrets.

---

## CRD Specification & Examples

Define a DbConfigSync Custom Resource to orchestrate synchronization. Below are examples demonstrating standard and advanced table-mapping scenarios.

### 1. Arbitrary Database Table & Explicit Key Mapping

When querying tables not specifically structured for configuration storage, use the dynamic scanning capability and the keyMapping block to rename keys.

```yaml
apiVersion: config.operator.io/v1
kind: DbConfigSync
metadata:
  name: billing-config-sync
  namespace: operator-system
spec:
  targetSecret: "billing-shared-env"   # a Secret, because it holds a license key
  refreshInterval: "10s"

  databases:
    # Query postgres system_metadata table and map columns to ENV names
    - type: postgresql
      connectionSecretRef:
        name: db-credentials
        key: postgres-uri
      query: "SELECT installation_id, license_key, api_version FROM system_metadata LIMIT 1"
      keyMapping:
        INSTALLATION_ID: "BILLING_INSTALLATION_ID"
        LICENSE_KEY: "BILLING_LICENSE_KEY"
        API_VERSION: "BILLING_API_VERSION"
```

*Note: Database columns are converted to uppercase keys during scanning. The keyMapping block matches these uppercase column names to map them to your desired Environment Variable.*

### 2. Standard Key-Value Tables & Value Transformations

```yaml
apiVersion: config.operator.io/v1
kind: DbConfigSync
metadata:
  name: app-config-sync
  namespace: operator-system
spec:
  targetSecret: "app-shared-env"   # a Secret, because DATABASE_URL holds a password
  refreshInterval: "10s"
  
  # Namespace mirroring configuration
  reflection:
    allowed: true
    allowedNamespaces: "app-dev,app-prod"
    autoEnabled: true
    autoNamespaces: "app-dev,app-prod"

  databases:
    # 1. PostgreSQL KV Database Source
    - type: postgresql
      connectionSecretRef:
        name: db-credentials
        key: postgres-uri
      query: "SELECT key, val FROM app_settings WHERE is_active = 1"

    # 2. Redis Hash Database Source
    - type: redis
      connectionSecretRef:
        name: db-credentials
        key: redis-uri
      query: "HGETALL settings:app"

  transforms:
    # Go Template transformation to build connection URI
    - name: "DATABASE_URL"
      type: "template"
      template: "postgres://{{.DB_USER}}:{{.DB_PASS}}@{{.DB_HOST}}:{{.DB_PORT}}/{{.DB_NAME}}?sslmode=require"
      
    # Concat explicit keys
    - name: "CORS_ALLOWED_ORIGINS"
      type: "join"
      separator: ","
      sourceKeys:
        - "CORS_WEB"
        - "CORS_MOBILE"
        
    # Regex join (extracts keys matching REDIS_NODE_\d+ alphabetically sorted)
    - name: "REDIS_CLUSTER_NODES"
      type: "join"
      separator: ";"
      sourcePattern: "^REDIS_NODE_\\d+$"
```

---

## Value Transformations Spec

The operator supports four types of processors under `transforms`. Use `targetSecret`, not `targetConfigMap`, when the output contains a credential. Base64 is an encoding, not encryption.

### Template (type: "template")
Interpolates Go-style template directives using the fetched database variables.
- **name**: The target environment variable name.
- **template**: The formatting template. All merged variables are accessible as fields (e.g. {{.VARIABLE_NAME}}).

### Join (type: "join")
Concatenates multiple database values into a single string.
- **separator**: String separator (e.g., ,, ;, or spaces).
- **sourceKeys**: Array of keys to fetch in a specific sequence.
- **sourcePattern**: Regular expression pattern. Matches all keys satisfying the pattern, sorts them alphabetically, and joins their values.

### Base64 (type: "base64")
Encodes or decodes one value.
- **sourceKey**: The input key.
- **operation**: `encode` (default) or `decode`.

### JSON path (type: "jsonpath")
Extracts a field from a JSON value.
- **sourceKey**: The key that holds the JSON.
- **jsonPath**: A dotted or bracketed path, for example `$.database.username` or `$.roles[0]`.

---

## Helm Chart Parameters

The following parameters are configurable in values.yaml or via the --set flag:

| Parameter | Description | Default |
|-----------|-------------|---------|
| `replicaCount` | Number of operator manager pod replicas | `1` |
| `image.repository` | Docker image repository | `ghcr.io/nkokkalis/dbconfigsync-operator` |
| `image.pullPolicy` | Image pull policy | `IfNotPresent` |
| `image.tag` | Docker image tag override | `""` (defaults to chart `appVersion`) |
| `serviceAccount.create` | Spec whether to create a ServiceAccount | `true` |
| `serviceAccount.name` | ServiceAccount name override | `""` |
| `rbac.create` | Setup ClusterRole and Bindings | `true` |
| `operator.watchNamespace` | Target namespace to watch for CRs | `"operator-system"` (blank for current namespace) |
| `resources` | Pod resource limits/requests | `cpu: 200m`, `memory: 256Mi` |

---

## Local Dry-Run Mode (Simulator)

For local development without a running Kubernetes cluster, you can run the operator in local mode. It polls database sources, generates a local .env configuration file, and mimics rolling updates by managing spawned child processes.

1. Create a `sync-config.json` in your local directory (standard JSON structure corresponding to the CRD spec). Local mode cannot read Kubernetes Secrets, so each source needs a `connectionUri`. Git ignores `sync-config.json` and `.env`; do not commit them. If the file does not exist, the simulator writes a sample.
2. Execute the simulator:
   ```bash
   go run main.go -mode local -config sync-config.json -env .env
   ```
3. Watch the terminal logs. When databases change, the operator updates .env and sequentially restarts registered child processes.

---

## License

Distributed under the BSD 3-Clause License. See `LICENSE` for details.

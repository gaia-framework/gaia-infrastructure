# Shared application storage on Azure

GAIA stores uploaded file bytes in Blob Storage. In a distributed installation, all API and worker replicas must reach the same private application container. Use a separate container for [temporary LiveKit recording output](../../gitops/examples/realtime-media/azure-blob.md) so staging cleanup cannot expire application files.

## Prepare the container

Choose a StorageV2 account that your application can reach through its storage firewall or private endpoint. GAIA's cloud Blob adapter uses a shared account key. Use an account dedicated to this trust boundary and confirm that it permits Shared Key authorization. The identity running the commands below uses Azure CLI sign-in and needs Blob data permissions in that account.

Set these values in your deployment shell:

```sh
export AZURE_STORAGE_ACCOUNT_NAME=youraccount
export BLOB_STORAGE_BUCKET_NAME=gaia-uploads
```

For a new container, create it before running migrations or starting GAIA:

```sh
az storage container create --auth-mode login \
  --account-name "$AZURE_STORAGE_ACCOUNT_NAME" \
  --name "$BLOB_STORAGE_BUCKET_NAME" --public-access off
```

For an existing container, skip creation. Inspect the selected container in either case:

```sh
az storage container show --auth-mode login \
  --account-name "$AZURE_STORAGE_ACCOUNT_NAME" \
  --name "$BLOB_STORAGE_BUCKET_NAME" \
  --query '{name:name, anonymousAccess:properties.publicAccess}'
```

Check the name and confirm anonymous access is disabled. A value of `blob` or `container` grants anonymous reads. Keep the container and its backups for as long as you retain the application data.

## Configure and verify GAIA

1. Set `BLOB_STORAGE_ENABLED=true`, `BLOB_STORAGE_PROVIDER=azure`, `AZURE_STORAGE_MODE=cloud` and the chosen `BLOB_STORAGE_BUCKET_NAME` in the shared runtime configuration. Deliver `AZURE_STORAGE_ACCOUNT_NAME` and `AZURE_STORAGE_ACCOUNT_KEY`, or a key-based `AZURE_STORAGE_CONNECTION_STRING`, through your deployment's secret manager. Apply the same storage settings to the migration job, API and workers. See the [distributed chart examples](https://github.com/gaia-framework/gaia-framework/blob/HEAD/charts/gaia-backend/examples/README.md).
2. Deploy and check the API's `/health/ready`. If object storage is unavailable, check the container name, credentials, private DNS and network access from the workloads.
3. In a test installation, sign in, upload a small file to the Media Library and record its SHA-256. Replace one API pod, wait for readiness and download the same item through GAIA. Verify the bytes match. If an enabled worker processes uploads, submit a file to that feature and verify its result as well.

# App Service and PostgreSQL

This root creates a private container registry, an image-pull identity scoped to it, a PostgreSQL Flexible Server, and two Linux web apps. By default the apps share one new Linux plan. To use a plan you already own, set `existing_plan_id` before the first apply and match `app_service_region` to its location. The owner of an external plan keeps its lifecycle. Switching a deployed stack from an owned plan to an external ID requires a separately reviewed state migration.

### Provision and deploy

1. Sign in to Azure, choose a region with App Service and PostgreSQL capacity, and register Microsoft.Web, Microsoft.ContainerRegistry, Microsoft.ManagedIdentity and Microsoft.DBforPostgreSQL. Use a fresh deployment directory or a separate remote state key.
2. Create an operator-owned tfvars file using the example below. Choose your own globally unique suffix, optional `names`, region, tags, operator public IPv4, and image references. In private inputs, supply `db_admin_password` and `api_settings` for **your application version**. Include its authentication signing and encryption keys, email sign-in/bootstrap settings for an initial owner and a separate runtime `POSTGRES_PASSWORD`. Get those values from your application's installation procedure or secret manager. Supply a matching runtime role through `runtime_login` (default `gaia`). Supply persistent object storage appropriate to your deployment if users will keep uploads.
3. From this directory run `terraform init`, `terraform plan -var-file=/private/site.tfvars -out=/private/site.plan`, review the plan and apply it with `terraform apply /private/site.plan`. Leave `enable_apps = false` for this first pass. Source your API and frontend images from your own builds or an accessible release. Push or import them into the registry named by `terraform output -raw registry_hostname`. Verify that the destination manifest digests match the source.
4. Prepare the fresh database using the steps below. Then set `enable_apps = true`, plan and apply again. Use `terraform output -json api_outbound_ips` as the value of `app_egress_ips` and apply the firewall update. App readiness can take several minutes while these discrete rules propagate. Review outbound IPs again if you change plans or scale. `site_allowed_cidrs` controls access to both sites and SCM. It defaults to your operator address. Configure your production ingress and SCM policy deliberately before opening the sites to users.
5. Check the API’s `/health/ready`, the frontend’s `/health` and its runtime API address. The example frontend uses `REACT_APP_API_BASE_URL` and `REACT_APP_API_BASE_PATH` in `web_settings`. With the example API and a synthetic owner, run the [application approval test](../../../../tests/terratest/README.md#application-approval) using `INITIAL_OWNER_EMAIL` and `INITIAL_OWNER_PASSWORD` in the process environment. This signs in, saves a conversation and approves one deterministic app-owned tool call.

```hcl
subscription_id = "<subscription-id>"
suffix          = "example1234"
region          = "eastus2"
operator_ip     = "192.0.2.10"
api_image       = "apps/api:<immutable-release>"
web_image       = "apps/web:<immutable-release>"
tags            = { application = "gaia", environment = "evaluation" }
enable_apps     = false
web_settings = {
  REACT_APP_API_BASE_URL  = "https://gaia-api-example1234.azurewebsites.net"
  REACT_APP_API_BASE_PATH = "/api/v1"
}
```

### Migrate the database

Use a TLS-verified `psql` connection as the deployment/database owner. Set `PGHOST` to `terraform output -raw database_host`, `PGDATABASE`, `PGUSER`, `PGPASSWORD`, `PGSSLMODE=verify-full`, and a trusted `PGSSLROOTCERT`. Set `GAIA_DB_ROLE` and `GAIA_DB_PASSWORD` to the API's separate runtime login and password. From the repository root:

1. Run `psql -X -f database/postgres/prepare.sql`. It creates the runtime login on a fresh database and enables the required extensions.
2. Run the **deployed API image's** migration entrypoint using the database owner, the image's GAIA runtime configuration and TLS verification. For the qualified example image, invoke Node in that image with `/app/node_modules/knex/bin/cli.js --knexfile /app/node_modules/@gaia-framework/backend-core/build/knexfile.js --env pg migrate:latest`. Set `GAIA_FRAMEWORK_CONFIG_DIR=/app`, `DATABASE_TYPE=pg`, `POSTGRES_DATABASE_URL` to the PostgreSQL hostname, `POSTGRES_DATABASE_NAME`, `POSTGRES_USER`, `POSTGRES_PASSWORD` and both PostgreSQL SSL flags. Use your own application's command if it extends the migrations.
3. Run `psql -X -f database/postgres/grant-runtime.sql` as the migration owner. The API login can read and write application data and validate the schema. Reserve DDL for the migration job. Run migrations before each upgrade and check API readiness afterward.

### Private workflow services

Set `api_virtual_network_subnet_id` to an existing subnet in the App Service region delegated to `Microsoft.Web/serverFarms`. The API can then connect to private endpoints such as a self-hosted Temporal frontend. Configure DNS, routes and network rules so the API can reach the endpoint and port. The frontend web app uses its ordinary outbound connection. [App Service VNet integration](https://learn.microsoft.com/en-us/azure/app-service/configure-vnet-integration-enable)

Before retiring that subnet, clear `api_virtual_network_subnet_id` and apply while the API site still exists. Azure can retain a service association link if the site is deleted while connected. [Removing an orphaned App Service subnet association](https://learn.microsoft.com/en-us/azure/app-service/overview-vnet-integration#cleaning-up-orphaned-service-association-links-sal)

### Optional configuration mount

The stack also works with image-bundled config. For a separate YAML file, upload it to a private Blob container you own and configure `config_mount` with `name`, `type = "AzureBlob"`, `account_name`, `share_name` (the container), and `mount_path = "/Config"`. Supply `mount_access_key` privately. The root references the existing storage. Set `api_startup_command` to the arguments accepted by **that image**. The example accepted `--config /app/config.yaml --config /Config/deployment.yaml`. Its override used `database.migrations.mode: validate`. Mounts that use an account key place it in Terraform state. [Azure storage mounts](https://learn.microsoft.com/azure/app-service/configure-connect-to-azure-storage?tabs=linux)

### Retire a rehearsal

Back up retained data first. Review a saved `terraform plan -destroy` for this root, apply it and confirm the test group is gone. Delete operator-created **test** resources in that group such as a test configuration account before destroying the group. Reused plans and storage must live outside the group's deletion boundary.

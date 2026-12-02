# Prepare a GAIA PostgreSQL database

These are two psql scripts for installations that use separate migration and runtime identities. Terraform creates the server and database. The application image still owns the schema migrations.

1. Select the new application database and connect with a migration login authorized to create the runtime role and the required extensions. On Azure Flexible Server allowlist vector and uuid-ossp first. Set GAIA_DB_ROLE and GAIA_DB_PASSWORD using a private secret source. Run `psql -X -f database/postgres/prepare.sql` with your normal PG connection environment and verified TLS. This creates the login if missing, enables the extensions, and grants database CONNECT and schema USAGE. An existing login keeps its current password.
2. Run the migration entrypoint supported by your exact application image against this database using the migration identity. Stock and consumer images may start differently.
3. Run `psql -X -f database/postgres/grant-runtime.sql` as the role that owns the migrated objects. This grants table and sequence access and installs default grants for future objects created by that same role in public. If a later migration runs as a different owner, set up its default privileges too.
4. Start GAIA using the runtime login. Verify a persisted write and check that the runtime role has no schema CREATE privilege. Check existing PUBLIC grants on older or reused databases separately.

The scripts are unnecessary for SQLite or an installation that already manages equivalent PostgreSQL permissions. They intentionally stay outside Terraform state and Terraform provisioners. See the [App Service runbook](../../terraform/azure/stacks/appservice-postgres/README.md) for the complete sequence.

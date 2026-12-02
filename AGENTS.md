# Repository instructions

Follow [CONTRIBUTING.md](CONTRIBUTING.md) for branch targets, versioning, release merges and validation. Start routine work from `develop` and target `develop` in contributor PRs. Reserve `master` for a maintainer's release or hotfix PR.

Keep Terraform modules and operator overlays reusable. Use example values in tracked files and keep real deployment state, credentials and operator overrides outside Git. Run the relevant local checks in the [test guide](tests/README.md). Report mocked plans, local renders and live infrastructure tests separately. Provision billable resources only when authorized.

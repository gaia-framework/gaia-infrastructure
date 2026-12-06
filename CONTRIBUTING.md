# Contributing to GAIA infrastructure

`master` is the stable release branch. Start contributions from `develop` and select **develop** as the base when opening your pull request. This includes changes to Terraform modules, stacks, Kubernetes manifests, examples, workflows and documentation.

For a security issue, follow the [private reporting instructions](SECURITY.md).

```sh
git clone https://github.com/YOUR-ACCOUNT/gaia-infrastructure.git
cd gaia-infrastructure
git remote add upstream https://github.com/gaia-framework/gaia-infrastructure.git
git fetch upstream
git switch -c feature/describe-the-change upstream/develop
```

Keep installation-specific overlays, state, credentials and private configuration in your deployment repository. Describe what changes for an existing installation, the checks you ran, and any migration steps. Run `terraform fmt -check -recursive` for Terraform changes and render edited overlays with `kubectl kustomize PATH`. See the [test guide](tests/README.md) for mocked plans and purpose-built live tests. Cloud rehearsals incur costs and require an explicitly selected disposable environment.

## Choosing an infrastructure version

A tag such as `v1.2.0` identifies one snapshot of this entire repository. Operators can use that tag in a Terraform Git module source (`?ref=v1.2.0`) or an Argo CD Application (`targetRevision: v1.2.0`). These are examples of the tag format. Choose a published tag from [Releases](https://github.com/gaia-framework/gaia-infrastructure/releases). Framework packages, charts and images have their own versions.

Maintainers choose the bump for the operator-facing change. Use a patch for a compatible fix, a minor for an optional capability, and a major for a breaking change such as removing a supported module input or requiring a manual state migration. Contributors describe the impact in their PR. There is no package version or changeset to edit.

## Maintainer release flow

1. Push the initial `master` and create `develop` from it. After the first **Validate infrastructure** run, configure GitHub rules for both branches to require a pull request and the `terraform` and `acceptance` checks. Keep merge commits enabled. If a feature PR accidentally targets `master`, edit its base to `develop`; validation runs again on the same commit.
2. Cut `release/X.Y.Z` from tested `develop`. For an urgent correction to the stable version, cut `hotfix/X.Y.Z` from `master`. Pushes to `develop` calculate an alpha version. Pushes to release and hotfix branches verify a beta against the selected version and show it in the Actions summary. These previews create no tags.
3. Open a same-repository release or hotfix PR targeting `master`. Review the final diff, Terraform plans or migration guidance as applicable, and wait for validation. Select **Create a merge commit**. The workflow verifies the reviewed head is the merge's second parent and that the stable version advances.
4. The workflow tags the exact stable merge `vX.Y.Z` and creates its GitHub Release with generated notes. Include upgrade instructions in the release PR for operator-facing changes. If release creation is interrupted, rerun the failed workflow. Existing tags must still resolve to that merge.
5. After a stable release or hotfix, the workflow opens a sync PR from the released `master` commit into `develop`. Approve its checks if prompted and use a merge commit.

The release workflow runs in the upstream repository. Forks can run validation. A normal contributor PR, the initial repository upload and an ordinary push to the stable branch create no release. The first version is selected when maintainers cut the first release branch.

To test changes to release automation, install GitVersion.Tool 6.8.0 and run `python3 tests/release-flow.py`. Set `GITVERSION_EXE` if `dotnet-gitversion` is outside your PATH. The rehearsal creates temporary local Git repositories and exercises first release, hotfix, retries, tag conflicts and rejected merge types.

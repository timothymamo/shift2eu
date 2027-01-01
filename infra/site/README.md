# infra/site

Reference: the OpenTofu configuration of the site's Scaleway hosting, its inputs and outputs, the
placeholders of [the site runbook](../../docs/site-runbook.md) and the offline check, from the files in
this directory. It creates the project that holds only the site's bucket, the bucket (versioned, website
mode, its bucket policy), the deploy IAM application and its policy, the Edge Services Starter plan and
pipeline in front of the bucket, and the site's front: one Serverless Container running the pinned Caddy
image with the `Caddyfile` beside it, serving `www.shift2eu.com` and the apex in front of the pipeline.
The deploy API key, the state bucket, the Namecheap records and the GitHub `site` environment are made by
hand, in the runbook's steps R0 to R15, which the maintainer follows. Why:
[ADR 0039](../../docs/adr/0039-create-the-sites-scaleway-hosting-with-opentofu.md) and
[ADR 0045](../../docs/adr/0045-front-the-site-with-a-serverless-container-running-a-pinned-caddy.md).

## Files

- `versions.tf`: OpenTofu and the `scaleway/scaleway` provider, pinned exactly; the `s3` backend on
  Scaleway's endpoint with state locking (`use_lockfile`), partially configured (`backend.hcl.example`).
- `providers.tf`: the provider, with the organization and region and no default project.
- `main.tf`: the project, the bucket, IAM and Edge Services; `container.tf`: the front's namespace, its
  container (the Caddy pin, which Renovate moves, and the cost pins `dev/infra-rules.sh` holds) and its
  two custom domains; `Caddyfile`: what the container runs, byte for byte; `outputs.tf`: the IDs and
  endpoints the runbook's hand steps need.
- `variables.tf`: the inputs (below).
- `.terraform.lock.hcl`: every hash the registry publishes for the provider version, whatever the
  `-platform` list: an `h1` hash for each platform the provider ships (13 for scaleway/scaleway 2.93.0) and the `zh` set from
  its signed `SHA256SUMS`. After a provider change, refresh it with
  `dev/tofu.sh -chdir=infra/site providers lock -platform=darwin_arm64 -platform=linux_amd64 -platform=linux_arm64`;
  the three `-platform` flags make tofu download and verify those platforms' packages. The "Infra tools"
  workflow's `verify-provider-lock` job regenerates it the same way in a scratch copy of this root and
  fails unless its hash set equals the committed one (`dev/infra-lock-compare.sh`). A weekly failure
  there means the registry's published set changed: refresh the lock file with the command above.
- `tests/`: `tofu test` files, with the Scaleway provider mocked.

## Inputs

In `terraform.tfvars` (from `terraform.tfvars.example`) and `backend.hcl` (from `backend.hcl.example`),
git-ignored, on the admin machine only (runbook R2).

| Variable | Default | Notes |
|---|---|---|
| `organization_id` | none | |
| `admin_principal` | none | The maintainer's own `user_id:` or `application_id:`, R0's `$ME` |
| `region` | `nl-ams` | |
| `bucket_name` | `shift2eu-site-www` | |
| `public_read` | `false` | `true` only if R5 finds that Edge Services cannot serve private objects |
| `front_domains` | `false` | `true` only once R8's records point at the container |
| `pipeline_www` | `false` | The pipeline serves only its default endpoint; R8's rollback sets it `true`, which restores the pipeline's www domain and its TLS stage |

tofu loads `terraform.tfvars`, then `terraform.tfvars.json`, then every `*.auto.*`: keep exactly one of
`terraform.tfvars` or `terraform.tfvars.json` on the admin machine (git tracks neither). A
`*.auto.tfvars`, which tofu would load too, is refused (`[tfvars-file]`), so no committed file can
override those values. `tofu test` loads a `terraform.tfvars` in `infra/site` (and in `tests/`) without
being asked: on the admin machine the offline tests run with the maintainer's values, in CI with the
defaults.

## The runbook's placeholders

| Placeholder | Value | Set in |
|---|---|---|
| `<state-bucket>` | The state bucket, in the admin project | R1 |
| `<owner>` | The repository's owner | |
| `$REGION` | `region` in `terraform.tfvars`, else `variables.tf`'s default | R0 |
| `$ADMIN_PROJECT` | Your key's default project, where the state is | R0 |
| `$ME` | Your key's owner, as a bucket-policy principal | R0 |
| `$P` | Output `project_id` | R4 |
| `$A` | Output `deploy_application_id` | R4 |
| `$B` | Output `bucket_name` | R4 |
| `$E` | Output `edge_endpoint`, the DNS stage's default FQDN | R4 |
| `$PL` | Output `pipeline_id` | R4 |
| `$NS` | Output `container_namespace_id`, its region prefix stripped | R4 |
| `$CE` | Output `container_endpoint`, without `https://` and the trailing `/` | R4 |

## The offline check

`make infra-check` (part of `make check`, and CI's test-tools job, behind the Test check) runs
`dev/infra-check.sh`: no credential, no call to Scaleway, no state passphrase (the state is not
encrypted, ADR 0039). It runs `fmt`, `validate` and `test`, then the static rules of
`dev/infra-rules.sh`, which lists every rule by its tag (`[tfvars-file]`, `[resource-type]`,
`[container-lifecycle]` and the rest); `dev/infra-rules.awk` holds the resource-type allow list, which a
new resource type extends in the same PR. `init`, `validate` and `test` run in every applied root (each
directory directly under `infra/`).

`dev/infra-check.sh` runs tofu with none of the caller's `SCW_*`, `AWS_*` or `TF_*` variables and no Scaleway or AWS
configuration file, so it cannot reach Scaleway even where the maintainer's keys are exported. Only the
maintainer runs `init` with the backend, `plan` and `apply`, on the admin machine, always through
`dev/tofu.sh`, which re-checks the pinned release's SHA-256 and extracts it afresh on every run. Agents
never do.

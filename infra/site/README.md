# infra/site

The OpenTofu configuration of the site's Scaleway hosting (PRD #297 milestone 3, issue #422,
[ADR 0039](../../docs/adr/0039-create-the-sites-scaleway-hosting-with-opentofu.md)): the project that holds
only the site's bucket, the bucket (versioned, website mode, its bucket policy), the deploy IAM
application and its policy, the Edge Services Starter plan and pipeline in front of the bucket, and the
site's front: one Serverless Container running the pinned Caddy image with the `Caddyfile` beside it,
serving `www.shift2eu.com` and the apex in front of the pipeline (milestone 4,
[ADR 0045](../../docs/adr/0045-front-the-site-with-a-serverless-container-running-a-pinned-caddy.md)).
The deploy API key, the state bucket, the Namecheap records and the GitHub `site` environment are made by
hand, in [the site runbook](../../docs/site-runbook.md) (R0 to R14, PRD #297's *Runbook*), which the
maintainer follows.

- `versions.tf`: OpenTofu and the `scaleway/scaleway` provider, pinned exactly; the `s3` backend on
  Scaleway's endpoint with state locking (`use_lockfile`), partially configured (`backend.hcl.example`).
- `providers.tf`: the provider, with the organization and region and no default project.
- `main.tf`: the project, the bucket, IAM and Edge Services; `container.tf`: the front's namespace, its
  container (the Caddy pin, which Renovate moves, and the cost pins `dev/infra-rules.sh` holds) and its
  two custom domains; `Caddyfile`: what the container runs, byte for byte; `outputs.tf`: the IDs and
  endpoints the runbook's hand steps need.
- `variables.tf`: the inputs (`terraform.tfvars.example`): `organization_id` and `admin_principal` have no
  default; `region` defaults to `nl-ams`, `bucket_name` to `shift2eu-site-www`, `public_read` to `false`
  (set it only if the runbook's R5 finds that Edge Services cannot serve private objects), and
  `front_domains` to `false` (set it only once R8's records point at the container), and `pipeline_www`
  to `false` (the pipeline serves only its default endpoint; R8's rollback sets it `true`, which restores
  the pipeline's www domain and its TLS stage).
- `.terraform.lock.hcl`: every hash the registry publishes for the provider version, whatever the
  `-platform` list: an `h1` hash for each platform the provider ships (13 for scaleway/scaleway 2.93.0) and the `zh` set from
  its signed `SHA256SUMS`. After a provider change, refresh it with
  `dev/tofu.sh -chdir=infra/site providers lock -platform=darwin_arm64 -platform=linux_amd64 -platform=linux_arm64`;
  the three `-platform` flags make tofu download and verify those platforms' packages. The "Infra tools"
  workflow's `verify-provider-lock` job regenerates it the same way in a scratch copy of this root and
  fails unless its hash set equals the committed one (`dev/infra-lock-compare.sh`, issue #434). A weekly
  failure there means the registry's published set changed: refresh the lock file with the command above.
- `tests/`: `tofu test` files, with the Scaleway provider mocked.

`make infra-check` (part of `make check`, and CI's test-tools job, behind the Test check) runs `dev/infra-check.sh`: no credential, no
call to Scaleway, no state passphrase (the state is not encrypted, ADR 0039). Besides `fmt`, `validate`
and `test`, it runs the static rules of `dev/infra-rules.sh` (which lists them): among them no API key
resource, no bucket ACL or `visibility`, exactly one IAM application and policy, only `scaleway/scaleway`,
local modules only, none in a directory starting with `.` and none naming an applied root, one `s3`
backend for every applied root, no configuration file directly in `infra/`, no provider `api_url` and no
provider setting but `organization_id` and `region` (`[provider-setting]`), top-level blocks of the
allowed types only (`[block-type]`: no `moved`, `removed`, `check` or `override_resource`), and in a
test's `run` and `mock_provider` only the nested blocks tofu test reads there (`[test-nested-block]`), a lock file of
only the lines `tofu init` writes for `scaleway/scaleway` (`[lock-file]`), no
override, JSON or hidden (`.`-named, which OpenTofu ignores) files, every test file mocking the
provider, no `provisioner` or `connection` block, no `*.auto.tfvars` (`.json` too), no setting in the
`s3` backend block beyond `key`, `use_lockfile` and the four `skip_*` ones, no `scaleway_object` (the
release deploys the objects), no call, in a configuration or test file, of a function that reads the
local machine (`file`, `templatefile`, `templatestring`, `fileset`, `pathexpand`, `abspath`, ...) but
exactly `file("${path.module}/Caddyfile")` in a configuration file, every `scaleway_container` at the cost
pins (`max_scale = 1`, `cpu_limit = 140`, `memory_limit_bytes = 268000000` as literals, `min_scale` 0 or 1,
as a literal or a local set to one, with exactly one postcondition on `self.min_scale`, comparing that same
expression, and exactly one postcondition `self.https_connections_only == false`, `image` exactly
`local.caddy_image`, no deprecated `memory_limit` or `http_option`), a container's
`environment_variables`, if set, once and as an object literal whose one key is `UPSTREAM`, with no
`environment` block and no `secret_environment_variables`, and no environment variable of either kind,
attribute or block, on a `scaleway_container_namespace`, whose variables reach every container in it
(`[container-environment]`), no `ignore_changes` (but an empty list), `replace_triggered_by` or
`enabled` in the `lifecycle` of a `scaleway_container` or a `scaleway_container_namespace`
(`[container-lifecycle]`: the postconditions and the precondition that the DNS stage's `default_fqdn` is
not empty, ADR 0045, stay allowed), nothing
in a `terraform` block but `required_version`, `required_providers`, `backend` and `cloud`
(`[terraform-setting]`: no `encryption`, whose `external` key provider runs a local command), no `import`
block, no `mock_provider` with a `source` and no `*.tfmock.hcl` or `*.tfmock.json` file, and only the
resource types `infra/site` uses today, no data or ephemeral type (`[resource-type]`). A new resource type
extends that allow list in `dev/infra-rules.awk` in the same PR as the resource.
`init`, `validate` and `test` run in every applied root (each directory directly under `infra/`).

`tofu test` loads a `terraform.tfvars` in `infra/site` (and in `tests/`) without being asked: on the admin
machine, where the maintainer's copy lives, the offline tests run with the maintainer's values, while CI,
which has none, runs them with the defaults. tofu loads `terraform.tfvars`, then `terraform.tfvars.json`,
then every `*.auto.*`: keep exactly one of `terraform.tfvars` or `terraform.tfvars.json` on the admin
machine (git tracks neither). A `*.auto.tfvars`, which tofu would load too, is refused (`[tfvars-file]`),
so no committed file can override those values.
It runs tofu with none of the caller's `SCW_*`, `AWS_*` or `TF_*` variables and no Scaleway or AWS
configuration file, so it cannot reach Scaleway even where the maintainer's keys are exported. Only the
maintainer runs `init` with the backend, `plan` and `apply`, on the admin machine, always through
`dev/tofu.sh`, which re-checks the pinned release's SHA-256 and extracts it afresh on every run. Agents
never do.

# Review instructions

The review gate (vks/review-code-gate, triggered by this repo's claude-review-bridge job) reads
this file from the merge request's **target** branch and injects it into the review: changes to
it take effect once they are merged.

This repo is the VNG Cloud block storage CSI driver (`bs.csi.vngcloud.vn`): it runs inside customer
clusters and creates, attaches, detaches, resizes and deletes their real vServer volumes and
snapshots. A wrong success leaves a disk attached while Kubernetes thinks it is free (or deletes
the PV object while the volume lives on); a wrong error blocks node drain and PVC deletion; extra
API calls eat a quota bucket the whole project shares.

## What Important means here

Important = a customer's volume ends up in the wrong state, a workload cannot get or release its
disk, or the driver breaks on upgrade:

- False success (`pkg/cloud/cloud.go`, `pkg/driver/controller.go`): attach, detach, delete or
  modify returns success after its wait budget, the gRPC context or the rate limiter ran out -
  every such path must return an error (CSI-INV-01, guarded by `pkg/cloud/cloud_volume_op_test.go`
  and `pkg/cloud/ratelimit_test.go`). Attach is a success only when the volume is IN-USE on the
  requested instance; a stale `VmId` on an AVAILABLE volume does not count (CSI-INV-04).
- Wait loops: a volume wait that ignores the gRPC context, sets a backoff `Cap`, or starts far
  above ~1s, so the handler outlives the sidecar timeout and keeps its inflight key (CSI-INV-02).
- Detach (`ControllerUnpublishVolume`, `pkg/driver/internal/breaker.go`): volume NotFound,
  AVAILABLE, IN-USE on another instance or server NotFound must stay a success (CSI-INV-03); while
  the detach circuit breaker is open the RPC must return `codes.Internal` with its own message,
  not "CANNOT Detach", so external-attacher keeps the VolumeAttachment and its finalizer
  (CSI-INV-05, `pkg/driver/controller_detach_test.go`, `pkg/driver/errors_test.go`).
- Delete (`DeleteVolume`, `DeleteSnapshot`): a volume IaaS cannot delete yet (IN-USE, changing
  state) must return an error and emit `IaaSOperationStalled` on the PV, never a success and never
  only "context deadline exceeded" (CSI-INV-06, `pkg/driver/controller_delete_test.go`).
- API quota (`pkg/cloud/ratelimit.go`, `errclass.go`, `project_scope.go`): new retries, polling
  or calls per RPC that multiply requests against the shared per-project bucket; an error class
  change that turns a retryable error into a permanent one or the reverse.
- Node plugin (`pkg/driver/node.go`, `cmd/hooks/prestop.go`): `NodeGetInfo` or registration made
  to depend on a call to IAM or the IaaS API, so a network error drops the driver from the node
  (CSI-INV-10); a PreStop drain that can hang the node shutdown or skip this node's attachments.
- Upgrade compatibility: a flag, env var, RPC capability or published metric name
  (`pkg/metrics/names.go`, `vks_csi_*`) renamed or removed, so the Helm chart in vks-helm-charts or
  the dashboards and alerts break; a volume tag or parameter format that existing PVs or
  StorageClasses no longer parse.
- Security: client secrets, tokens or request bodies with credentials in logs, errors or events;
  a real credential committed anywhere in the tree.
- CI gates in `.gitlab-ci.yml`: a change that lets a gate fail open (job green while the check did
  not run or could not post its result) - including a dropped or narrowed `claude-review-bridge`
  rule, or any change to that job's `trigger`, `strategy`, `allow_failure`, `inherit`,
  `variables` or `forward` (the review itself runs in vks/review-code-gate). The build must keep
  a `vN.N.N`-prefixed VERSION build arg (k8s.io/component-base panics at startup otherwise).

Style, naming, refactoring, log wording and missing tests are Nit at most.

## Cap the nits

Report at most 5 Nits per review.

## Do not report

- `CHANGELOG.md`, versions and release tags (semantic-release writes them).

Formatting and import order are Nit at most.

## Also check

- A bug-fix merge request: does it fix the root cause, or only the symptom the report showed?
- `vngcloud-manage-csi-driver` shares the `pkg/cloud` + `pkg/driver` code of this repo: a fix to a
  shared path should say whether the sibling driver needs the same change.
- A change that makes a line of `CLAUDE.md` or `REVIEW.md` wrong (a renamed path, a removed knob, a
  changed flow): name the line that is now out of date.

## Evidence

- A behavior claim needs a `file:line` citation in the code at the merge request's HEAD, not an
  inference from names.
- The same mistake in several places is one finding: name the class of bug and list every
  location, instead of one finding per instance.
- A bug that already exists on the target branch and that this merge request does not introduce
  is Pre-existing, never Important.

## Summary

- Start with the number of findings that need action.
- When there is nothing to fix, say so in one short sentence - no filler.

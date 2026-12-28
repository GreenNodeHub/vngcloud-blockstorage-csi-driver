## [1.7.0](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/compare/v1.6.4...v1.7.0) (2026-12-28)

### Features

* **controller:** resolve VolumeAttributesClass volume types without the sidecar ([!28](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/28), tytv2, [885835e](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/885835ee0664869c18c8ad2e1fa1a196dd74aea5))
  A VolumeAttributesClass reaches the driver as mutable_parameters on CreateVolume and ControllerModifyVolume. Until now the driver read only the "volume-type" key and passed its value to the IaaS as is, so a VAC using the StorageClass key "type", or a type name such as ssd-iops3000, did nothing or...


### Bug Fixes

* **cloud:** blame only the target type for a missing volume type ([!28](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/28), tytv2, [b552760](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/b552760325fb8335eb362ae5563dabda8d46d524))
  ResizeOrModifyDisk turned any "volume type not found" from the zone check into InvalidArgument for the target type. When the volume's own type is the one gone from the catalog, the valid target was reported as missing and the change marked infeasible. Map it only when the missing ID is the target...

* **cloud:** drive every step of a cross-zone volume migration ([!29](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/29), tytv2, [563919f](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/563919f5668e93595e6e9613aca203adfcdaa7d5))
  vServer migrates a volume to a type of another zone (nvme <-> ssd) in three commands: INIT-MIGRATE, MIGRATE and CONFIRM-MIGRATE. The driver sent the first one and then only read the volume, and a retry did not send anything either while the volume was MIGRATING, so a migration that waits for its ...

* **cloud:** keep the IaaS error class on resize and reject an unknown type ID ([!28](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/28), tytv2, [75cbf89](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/75cbf89f677595c90cf61de5b56fa947a188689b))
  ResizeOrModifyDisk returns its IaaS failures wrapped so a caller can still read their status and SDK code. A CreateVolume retry whose resize fails now returns that error as is, so the PVC event and the IaaS error metric name the real reason (throttled, permission denied, ...) instead of "unknown".

* **cloud:** resize an existing volume by its ID on a CreateVolume retry ([!28](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/28), tytv2, [eb02024](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/eb02024b04632e5310c73e614c6549aaa7cceb3a))
  EitherCreateResizeVolume passed the volume type and the volume ID to NewResizeBlockVolumeByIdRequest in the wrong order, so the resize went to /volumes/<volume-type-id>/resize. A CreateVolume retry that found the disk of an earlier attempt with another type or a smaller size failed on every retry...

* **cloud:** return the existing volume when its resize is unchanged ([!28](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/28), tytv2, [6e4f376](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/6e4f37698c39eb2966c2bb6a8127593cb44c6b65))
  When vServer answers a resize with "volume size or volume type must be changed", the SDK returns no volume, and EitherCreateResizeVolume handed that nil on: CreateVolume then dereferenced it. With the resize now sent to the right volume ID this branch is reachable on a CreateVolume retry, so retu...

* **controller:** accept sidecar metadata keys in VAC parameters ([!28](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/28), tytv2, [62c9844](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/62c9844232182628b20f5d752464d1130c538688))
  csi-resizer --extra-modify-metadata adds csi.storage.k8s.io/pvc/name, pvc/namespace and pv/name to the mutable parameters. The VAC parser refused them as unknown keys, so every ControllerModifyVolume would be infeasible with that flag on. Keys under csi.storage.k8s.io/ are now skipped.

* **controller:** align VAC handling with aws-ebs-csi-driver ([!28](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/28), tytv2, [8049651](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/80496519d6a963e092a093309a50f76b1aa20354))
  Three gaps found by comparing with aws-ebs-csi-driver:

* **controller:** give a modify batch its full time after the resize lock ([!28](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/28), tytv2, [e978a5b](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/e978a5b55a80b8d2dca6a03fae3209bd8dff18df))
  executeModifyVolumeRequest started its 10-minute deadline before waiting for the volume's resize lock. Behind a long migration (seen on a dev cluster: ssd to nvme took more than 10 minutes), each queued batch spent most of its deadline waiting and gave up on the migration wait after one or two mi...

* **controller:** let the VolumeAttributesClass type win over the volume-type annotation ([!28](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/28), tytv2, [586c133](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/586c1339a845dd248f480025673de706c93e2cff))
  A PVC can keep the volume-type annotation of the volume-modifier sidecar era and name a VolumeAttributesClass too. CreateVolume checked the minimum size against the VAC type but then created the disk with the annotation's type, and csi-provisioner recorded the VAC as applied, so csi-resizer would...

* **controller:** reject any unresolved volume type name and keep the resize error message ([!28](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/28), tytv2, [4bdda1d](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/4bdda1d52be68a120ffd76628c4601ae87ffbd7e))
  CreateVolume now treats every value without the vtype- prefix that the zone lookup cannot resolve as an unknown type (InvalidArgument), the same rule as ControllerModifyVolume. Before, only names with exactly one dash got that answer; others reached GetVolumeTypeById and failed as Internal, so th...

* **controller:** report an ended modify request as not final ([!28](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/28), tytv2, [690793e](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/690793e673b1fc43a6d1b50fa55372fd5a4b2d1a))
  When the RPC ends before its coalesced batch is done, the batch goes on and may still change the disk. The driver answered Internal, a final code: csi-resizer took the volume as unchanged and could roll the PVC back to its old class without calling the driver while the disk moved on. Answer Deadl...

* **controller:** serialise expand and type change with a per-volume lock ([!28](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/28), tytv2, [b61df3b](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/b61df3bc192609582baa9062454df1b08ee356aa))
  Review of the previous commit: sending ControllerExpandVolume through the coalescing queue delayed every expand by the 30s window, ran it off the gRPC ctx and could still overlap two resizes of one volume.

* **controller:** settle volume type changes on every resize path ([!28](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/28), tytv2, [87ecc7d](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/87ecc7d81ea90733c3d5156570d2e3d4e5517a65))
  - ControllerExpandVolume goes through the same per-volume queue as ControllerModifyVolume, without a type: an expand that sent the type it read before a VolumeAttributesClass change could undo that change. - The CreateVolume retry that finds an existing disk resizes it through ResizeOrModifyDisk:...

* **controller:** skip superseded type changes and lock the sidecar path ([!28](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/28), tytv2, [a6dd7e4](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/a6dd7e41049efc88e962e789f2fe54486340940f))
  Modify batches waiting for a volume's resize lock are not served in order, and an execute outlives the 60s RPC that started it. A retried older batch could take the lock after a newer one and put the disk back on a type the PVC no longer asks for. Each batch now gets a per-volume generation and g...

## [1.6.4](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/compare/v1.6.3...v1.6.4) (2026-12-12)

### Bug Fixes

* **deps:** build with Go 1.26.12, bump golang.org/x/net to v0.64.0 ([!26](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/26), Tran Van Ty, [3686fb7](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/3686fb7ead2aa2dcee5bec2948050d0ee724e697))
  Fixes GO-2026-7037/7039/7049/7051/7052 (Go 1.26.11 standard library, golang.org/x/net v0.60.0), which fail govulncheck and so block build-prod of v1.6.3. The go-runner base image stays on go1.26.11: no go1.26.12 variant is published yet, and the driver binary is built with Go 1.26.12.

## [1.6.3](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/compare/v1.6.2...v1.6.3) (2026-12-12)

### Bug Fixes

* **deps:** bump go.opentelemetry.io/otel/sdk and trace to v1.47.0 (GO-2026-6974) ([!18](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/18), Tran Van Ty, [8b516fc](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/8b516fc7687c41b0f58da496ab53cd01a8d3384f))

### Reverts

* docs(dockerfile): explain why the image intentionally runs as root ([!25](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/25), Tran Van Ty, [d46bcfc](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/d46bcfc01e6837027c4af5a0e27d7872b1d9cd42))

### Build System

* **deps:** pin the k8s.io cri-client, cri-streaming and externaljwt staging modules to v0.36.3 ([!20](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/20), Tran Van Ty, [1f143dc](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/1f143dc7d737a993cb416374dd443bec1dfa8271))

### Continuous Integration

* add the review gate (claude-review-bridge, REVIEW.md) and a commit-derived dev image tag ([!16](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/16), Tran Van Ty, [4689a30](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/4689a30431b8a72bd37ee8a1a25e872c40897ed8))
* **build-dev:** fail closed when the commit tag lookup errors; one build-dev per commit at a time ([!16](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/16), Tran Van Ty, [14c0e06](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/14c0e0607a1b62acd349a50a1b219e0b4f7e336e))
* **build-dev:** push the commit tag once, never overwrite it ([!16](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/16), Tran Van Ty, [7c33a16](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/7c33a1683aee8ead6623dee19952b343f585a757))
* check that the Dockerfile builds with GO_VERSION and its digest ([!12](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/12), Tran Van Ty, [677894a](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/677894ac7ac41c0d9400e8c059afc52d5e854d6c))
  New check-build-inputs job: the go.mod toolchain is go${GO_VERSION} and the Dockerfile GOLANG_IMAGE default is exactly golang:${GO_VERSION}@${GOLANG_DIGEST}, as in the other VKS repositories.

* let the release bot's tag push create the tag pipeline ([!10](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/10), Tran Van Ty, [18f7d0d](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/18f7d0d906e738544c2a1fb6a41daa1ce1f1ca2f))
  The release job created the tag pipeline through the trigger API with CI_JOB_TOKEN. For v1.6.2 GitLab answered 422: a pipeline created with the job token cannot load the private include devsecops/security-ci, so the tag got a failed pipeline with no jobs. The release bot now reads that project (v...

* one CI file for main and develop; develop pushes build the dev image ([!10](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/10), Tran Van Ty, [4ea4d62](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/4ea4d62a4c818ddfe4720fc3fdd6352f1a9c2eb9))
  Same model as vngcloud-load-balancer-controller: main and develop carry the same .gitlab-ci.yml. A push to develop runs the checks and build-dev; Run pipeline (web or API) on a branch builds the same dev image for it. The dev image keeps the former develop path and tag (60108-vks-public/vngcloud-...

* pin the build and CI images by digest ([!12](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/12), Tran Van Ty, [dda2510](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/dda2510c48cf04282c775a00f8a98b04c9b666a7))
  Default base images of the Dockerfile (golang, go-runner, debian-base, alpine) and every CI job image (golang, alpine, docker/dind, node, the devsecops scanners) now name a multi-arch index digest next to the tag, so a re-pushed tag cannot change what CI runs or a release ships. The certificate s...

* **release:** install semantic-release from a lockfile before exporting RELEASE_TOKEN ([!14](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/14), Tran Van Ty, [e139f8f](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/e139f8f7c25e1a5ce71fdb53ae5047a7d87cf096))
  The release job ran npx --yes -p semantic-release@... -p @semantic-release/...: only the top-level versions were pinned, the transitive tree was resolved on every run without integrity hashes, and install scripts ran while GL_TOKEN/GITLAB_TOKEN already held RELEASE_TOKEN. Install the same version...

* review gate only on MRs into main and develop (dev is a stale branch without REVIEW.md) ([!16](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/16), Tran Van Ty, [c32aa55](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/c32aa5534883a52dc06075ca8a72e5ca5f23ab12))

### Documentation

* **dockerfile:** explain why the image intentionally runs as root ([!23](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/23), vks-agent-bot, [cee6820](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/cee6820e51446182fb016a3191395b48dd14f17d))
  The node service must mount and format block devices (mount.SafeFormatAndMount), which requires root in a privileged pod, and one image serves both the controller and the node service, so no USER directive is set. Document this so the Semgrep dockerfile.security.missing-user.missing-user finding ...

## [1.6.2](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/compare/v1.6.1...v1.6.2) (2026-11-18)

### Bug Fixes

* bump go-runner base image to go1.26.11 to clear Critical stdlib CVEs ([!8](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/8), tuannt11, [54c24be](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/54c24be156b7d68c2343f162b4e9ed0e38492e48))

### Continuous Integration

* create the release tag pipeline as the release job user ([!7](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/7), Tran Van Ty, [a8c7272](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/a8c7272aabc24206a177dca5a0c5b63317f41060))
  The release bot pushes the tag, so the tag pipeline ran as the bot. The bot cannot read the private devsecops/security-ci project (a group access token bot cannot be a member of another group), so GitLab created that pipeline with no jobs and every release needed a hand-made tag pipeline.

* manual security-scan button on main, release behind the security gate ([!8](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/8), tuannt11, [ee8f449](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/ee8f4494c320bf4d695b870b0e55af396b28fe3b))

## [1.6.1](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/compare/v1.6.0...v1.6.1) (2026-11-12)

### Bug Fixes

* **ci:** start dind with dockerd so build-prod can reach it on loopback ([!6](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/6), Tran Van Ty, [ecadefd](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/ecadefdbd7c4c2bda2605ac4860747b6ca7cb550))
  With a flag as the first argument the dind entrypoint adds its default --host=tcp://0.0.0.0:2375, so the extra --host=tcp://127.0.0.1:2375 cannot bind and build-prod for v1.6.0 never reached the daemon. Starting the command with dockerd skips the defaults (same as the agentic repos on this runner).

## [1.6.0](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/compare/v1.5.2...v1.6.0) (2026-11-12)

### Features

* support Kubernetes 1.36 libraries and CSI spec 1.12 ([!4](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/4), Tran Van Ty, [e430e8a](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/e430e8aa48d3782c12e04647d929bf5355af65ff))
  Marks the release as a minor version: the driver moves to k8s.io 0.36, CSI spec 1.12 and Go 1.26 (see the build commit before).


### Build System

* Go 1.26.11, brotli v1.2.7 and compress v1.20.2 for govulncheck ([!4](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/4), Tran Van Ty, [cfc0da5](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/cfc0da529dba5f0e149e85aafb6ebd01ea284b55))
  GO-2026-6859 (net/http), GO-2026-6809 (crypto/x509), GO-2026-6888 (brotli) and GO-2026-6865 (klauspost/compress) are reachable from the driver and have fixed versions. The two k8s.io/kubernetes findings left have no fix yet.

* move to Kubernetes 1.36 libraries, CSI spec v1.12 and Go 1.26 ([!4](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/4), Tran Van Ty, [9f9fa62](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/9f9fa624486251e6a50f31a88c40bf45fe2cef4b))
  Prepares the driver for tenant clusters on Kubernetes 1.35-1.37


### Continuous Integration

* build and release main on GitLab with semantic-release ([!4](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/4), Tran Van Ty, [310f862](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/310f862ce5dc2fed616a9b3e0e02f186e54fd955))
  Replace the GitHub workflows of main with .gitlab-ci.yml: MR checks, a manual semantic-release job on main, and on release tags the security gate plus a manual build-prod that pushes the same paths as build_prod.yml (81-vks-public on HCM and the HAN registry, linux/amd64), so the chart needs no c...

* scope the release token and make build-prod safe to retry ([!4](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/merge_requests/4), Tran Van Ty, [ba21fe3](https://git.vngcloud.tech/vks/system-services/vngcloud-blockstorage-csi-driver/-/commit/ba21fe34090dce027afdf2666a2c8072acab7d49))
  - release job runs in the "release" environment (as vks-api-server), so RELEASE_TOKEN can be scoped away from the tag pipeline's scanners - semantic-release pushes over https (repositoryUrl), not the http origin - dind listens on loopback only - build-prod checks both registry logins before build...

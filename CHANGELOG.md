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

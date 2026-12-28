package driver

import (
	lctx "context"
	lerrors "errors"
	lfmt "fmt"
	lsync "sync"
	ltesting "testing"
	ltime "time"

	lcsi "github.com/container-storage-interface/spec/lib/go/csi"
	lvmrpc "github.com/vngcloud/vngcloud-csi-volume-modifier/pkg/rpc"
	lsdkEntity "github.com/vngcloud/vngcloud-go-sdk/v2/vngcloud/entity"
	lsdkErrs "github.com/vngcloud/vngcloud-go-sdk/v2/vngcloud/sdk_error"
	lsdkVolumeV2 "github.com/vngcloud/vngcloud-go-sdk/v2/vngcloud/services/volume/v2"
	lcodes "google.golang.org/grpc/codes"
	lstt "google.golang.org/grpc/status"
	lcoreV1 "k8s.io/api/core/v1"
	lmetav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	lfake "k8s.io/client-go/kubernetes/fake"
	lk8srecord "k8s.io/client-go/tools/record"

	lscloud "github.com/vngcloud/vngcloud-blockstorage-csi-driver/pkg/cloud"
	lsentity "github.com/vngcloud/vngcloud-blockstorage-csi-driver/pkg/cloud/entity"
	lserr "github.com/vngcloud/vngcloud-blockstorage-csi-driver/pkg/cloud/errors"
	lsconst "github.com/vngcloud/vngcloud-blockstorage-csi-driver/pkg/constant"
	lsinternal "github.com/vngcloud/vngcloud-blockstorage-csi-driver/pkg/driver/internal"
	lsk8s "github.com/vngcloud/vngcloud-blockstorage-csi-driver/pkg/k8s"
)

// A VolumeAttributesClass reaches the driver as mutable_parameters, on
// CreateVolume (csi-provisioner) and on ControllerModifyVolume (csi-resizer).
// The tests below pin three things: which keys a VAC may carry, that a type
// NAME is turned into the ID of that type in the volume's own zone, and that
// a bad VAC is an InvalidArgument - the one code csi-resizer treats as
// infeasible instead of retrying forever.

const (
	vacTestVolumeID    = "vol-11111111-0000-0000-0000-000000000000"
	vacTestZone        = "zone-b"
	vacTestTypeName    = "nvme-iops5000"
	vacTestTypeID      = "vtype-22222222-0000-0000-0000-000000000000"
	vacTestSCName      = "ssd-iops3000"
	vacTestSCTypeID    = "vtype-33333333-0000-0000-0000-000000000000"
	vacTestUnknownKey  = "iops"
	vacTestAnnotType   = "vtype-44444444-0000-0000-0000-000000000000"
	vacTestUnknownType = "nvme-iops9999"
)

func assertInvalidArgument(pt *ltesting.T, perr error) {
	pt.Helper()

	if perr == nil {
		pt.Fatal("err = nil, want InvalidArgument")
	}
	if got := lstt.Code(perr); got != lcodes.InvalidArgument {
		pt.Fatalf("code = %v (%v), want InvalidArgument", got, perr)
	}
}

func TestParseVACMutableParameters(t *ltesting.T) {
	tcs := []struct {
		name    string
		params  map[string]string
		want    string
		wantErr bool
	}{
		{"no parameters", nil, "", false},
		{"type key, the same key a StorageClass uses", map[string]string{VolumeTypeKey: vacTestTypeName}, vacTestTypeName, false},
		{"volume-type key, the legacy annotation key", map[string]string{AnnotationModificationKeyVolumeType: vacTestTypeName}, vacTestTypeName, false},
		{"both keys agreeing", map[string]string{VolumeTypeKey: vacTestTypeName, AnnotationModificationKeyVolumeType: vacTestTypeName}, vacTestTypeName, false},
		{"both keys disagreeing", map[string]string{VolumeTypeKey: vacTestTypeName, AnnotationModificationKeyVolumeType: vacTestSCName}, "", true},
		{"unknown key", map[string]string{vacTestUnknownKey: "5000"}, "", true},
		{"empty value", map[string]string{VolumeTypeKey: ""}, "", true},
		{"metadata csi-resizer adds with --extra-modify-metadata", map[string]string{VolumeTypeKey: vacTestTypeName, "csi.storage.k8s.io/pvc/name": "data", "csi.storage.k8s.io/pvc/namespace": "default", "csi.storage.k8s.io/pv/name": "pvc-1"}, vacTestTypeName, false},
		{"other key under the metadata prefix", map[string]string{VolumeTypeKey: vacTestTypeName, "csi.storage.k8s.io/fstype": "ext4"}, "", true},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *ltesting.T) {
			got, err := parseVACMutableParameters(tc.params)
			if tc.wantErr {
				assertInvalidArgument(t, err)
				return
			}
			if err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
			if got.VolumeType != tc.want {
				t.Fatalf("VolumeType = %q, want %q", got.VolumeType, tc.want)
			}
		})
	}
}

// modifyCloud records what ControllerModifyVolume asked of the cloud. The
// embedded nil Cloud panics on any call the test did not expect.
type modifyCloud struct {
	lscloud.Cloud

	mu           lsync.Mutex
	gotVolumeGet int
	gotZone      string
	gotType      string
	gotSize      int64
	resizeCalls  int
	lookupResult string
	resizeErr    error
	// volumeMissing makes GetVolume answer that vServer has no such volume.
	volumeMissing bool
	// resizeTimeLeft is how long the ctx of the last resize had to run.
	resizeTimeLeft ltime.Duration
}

func (s *modifyCloud) GetVolume(_ string) (*lsentity.Volume, lserr.IError) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.gotVolumeGet++
	if s.volumeMissing {
		// What getVolumeById returns for the SDK's not-found answer.
		return nil, lserr.NewError(new(lsdkErrs.SdkError).WithErrorCode(lsdkErrs.EcVServerVolumeNotFound))
	}
	return lsentity.NewVolume(&lsdkEntity.Volume{Id: vacTestVolumeID, ZoneId: vacTestZone, VolumeTypeID: vacTestSCTypeID}), nil
}

func (s *modifyCloud) GetVolumeTypeIdByName(pzoneID, _ string) (string, lserr.IError) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.gotZone = pzoneID
	return s.lookupResult, nil
}

func (s *modifyCloud) ResizeOrModifyDisk(pctx lctx.Context, _ string, pnewSize int64, poptions *lscloud.ModifyDiskOptions) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if deadline, ok := pctx.Deadline(); ok {
		s.resizeTimeLeft = ltime.Until(deadline)
	}

	s.resizeCalls++
	s.gotType, s.gotSize = poptions.VolumeType, pnewSize
	return 0, s.resizeErr
}

func newModifyTestService(pcloud lscloud.Cloud) *controllerService {
	return &controllerService{
		cloud:               pcloud,
		inFlight:            lsinternal.NewInFlight(),
		modifyVolumeManager: newModifyVolumeManager(),
		driverOptions:       &DriverOptions{modifyVolumeRequestHandlerTimeout: ltime.Millisecond},
	}
}

func modifyRequest(pparams map[string]string) *lcsi.ControllerModifyVolumeRequest {
	return &lcsi.ControllerModifyVolumeRequest{VolumeId: vacTestVolumeID, MutableParameters: pparams}
}

// The resize API only takes a type ID, and a name only means something
// inside one zone - the volume's, which a multi-zone cluster cannot assume
// is the controller's.
func TestControllerModifyVolumeResolvesTypeNameInTheVolumeZone(t *ltesting.T) {
	pcloud := &modifyCloud{lookupResult: vacTestTypeID}
	svc := newModifyTestService(pcloud)

	if _, err := svc.ControllerModifyVolume(lctx.Background(), modifyRequest(map[string]string{VolumeTypeKey: vacTestTypeName})); err != nil {
		t.Fatalf("ControllerModifyVolume() = %v, want nil", err)
	}

	if pcloud.gotZone != vacTestZone {
		t.Fatalf("type looked up in zone %q, want the volume's zone %q", pcloud.gotZone, vacTestZone)
	}
	if pcloud.gotType != vacTestTypeID {
		t.Fatalf("resize got type %q, want the resolved ID %q", pcloud.gotType, vacTestTypeID)
	}
}

// An ID needs no lookup, so it must not cost a GetVolume against the
// project's shared API quota.
func TestControllerModifyVolumePassesTypeIDThrough(t *ltesting.T) {
	pcloud := &modifyCloud{}
	svc := newModifyTestService(pcloud)

	if _, err := svc.ControllerModifyVolume(lctx.Background(), modifyRequest(map[string]string{AnnotationModificationKeyVolumeType: vacTestTypeID})); err != nil {
		t.Fatalf("ControllerModifyVolume() = %v, want nil", err)
	}

	if pcloud.gotVolumeGet != 0 {
		t.Fatalf("GetVolume called %d times for a type ID, want 0", pcloud.gotVolumeGet)
	}
	if pcloud.gotType != vacTestTypeID {
		t.Fatalf("resize got type %q, want %q", pcloud.gotType, vacTestTypeID)
	}
}

// The lookup answers with the name itself when the zone has no such type.
// Sending that name on would fail at the IaaS on every retry.
func TestControllerModifyVolumeRejectsUnknownTypeName(t *ltesting.T) {
	pcloud := &modifyCloud{lookupResult: vacTestTypeName}
	svc := newModifyTestService(pcloud)

	_, err := svc.ControllerModifyVolume(lctx.Background(), modifyRequest(map[string]string{VolumeTypeKey: vacTestTypeName}))
	assertInvalidArgument(t, err)

	if pcloud.gotType != "" {
		t.Fatalf("resize was called with %q, want no call", pcloud.gotType)
	}
}

func TestControllerModifyVolumeRejectsUnknownKey(t *ltesting.T) {
	svc := newModifyTestService(struct{ lscloud.Cloud }{})

	_, err := svc.ControllerModifyVolume(lctx.Background(), modifyRequest(map[string]string{vacTestUnknownKey: "5000"}))
	assertInvalidArgument(t, err)
}

// An attached volume cannot move to another volume type zone (ssd <-> nvme).
// Not InvalidArgument: csi-resizer must keep retrying, so the retry after the
// pod stops migrates the detached volume.
func TestControllerModifyVolumeNeedsDetachIsFailedPrecondition(t *ltesting.T) {
	pcloud := &modifyCloud{resizeErr: lfmt.Errorf("%w: attached", lscloud.ErrVolumeMustBeDetached)}
	svc := newModifyTestService(pcloud)

	_, err := svc.ControllerModifyVolume(lctx.Background(), modifyRequest(map[string]string{VolumeTypeKey: vacTestTypeID}))
	if got := lstt.Code(err); got != lcodes.FailedPrecondition {
		t.Fatalf("code = %v (%v), want FailedPrecondition", got, err)
	}
}

// A vtype- ID that vServer does not know comes back from the cloud as
// ErrInvalidArgument: csi-resizer must see InvalidArgument, an infeasible
// change, not a code it retries.
func TestControllerModifyVolumeUnknownTypeIDIsInvalidArgument(t *ltesting.T) {
	pcloud := &modifyCloud{resizeErr: lfmt.Errorf("%w: volume type %q does not exist", lscloud.ErrInvalidArgument, vacTestTypeID)}
	svc := newModifyTestService(pcloud)

	_, err := svc.ControllerModifyVolume(lctx.Background(), modifyRequest(map[string]string{VolumeTypeKey: vacTestTypeID}))
	assertInvalidArgument(t, err)
}

func (s *modifyCloud) ModifyVolumeType(_ lctx.Context, _, pvolumeType string, _ int) lserr.IError {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.resizeCalls++
	s.gotType = pvolumeType
	return nil
}

// A sidecar type change takes the same resize lock as an expand and a VAC
// type change: it reads the volume only once they have settled.
func TestModifyVolumePropertiesWaitsForTheResizeLock(t *ltesting.T) {
	pcloud := &modifyCloud{lookupResult: vacTestTypeID}
	svc := newModifyTestService(pcloud)

	unlock, err := svc.modifyVolumeManager.lockVolume(lctx.Background(), vacTestVolumeID)
	if err != nil {
		t.Fatalf("lockVolume() = %v", err)
	}

	req := &lvmrpc.ModifyVolumePropertiesRequest{Name: vacTestVolumeID, Parameters: map[string]string{AnnotationModificationKeyVolumeType: vacTestTypeName}}
	errs := make(chan error, 1)
	go func() {
		_, err := svc.ModifyVolumeProperties(lctx.Background(), req)
		errs <- err
	}()

	ltime.Sleep(50 * ltime.Millisecond)
	if n := pcloud.calls(); n != 0 {
		t.Fatalf("the sidecar path reached the cloud %d time(s) while the lock was held, want 0", n)
	}

	unlock()
	if err := <-errs; err != nil {
		t.Fatalf("ModifyVolumeProperties() = %v, want nil", err)
	}
	if n := pcloud.calls(); n != 1 {
		t.Fatalf("the sidecar path reached the cloud %d time(s) after the lock was released, want 1", n)
	}
}

// Batches waiting for the lock are not served in order. A batch that gets it
// after a newer one was formed must not apply its older type over the newer.
func TestExecuteModifyVolumeSkipsASupersededBatch(t *ltesting.T) {
	pcloud := &modifyCloud{}
	svc := newModifyTestService(pcloud)

	older, endOlder := svc.modifyVolumeManager.nextGeneration(vacTestVolumeID)
	defer endOlder()
	newer, endNewer := svc.modifyVolumeManager.nextGeneration(vacTestVolumeID)
	defer endNewer()

	_, err := svc.executeModifyVolumeRequest(vacTestVolumeID, &modifyVolumeRequest{modifyDiskOptions: lscloud.ModifyDiskOptions{VolumeType: vacTestSCTypeID}}, older)
	if !lerrors.Is(err, errModifySuperseded) {
		t.Fatalf("older batch: err = %v, want errModifySuperseded", err)
	}
	if n := pcloud.calls(); n != 0 {
		t.Fatalf("older batch reached the cloud %d time(s), want 0", n)
	}

	if _, err := svc.executeModifyVolumeRequest(vacTestVolumeID, &modifyVolumeRequest{modifyDiskOptions: lscloud.ModifyDiskOptions{VolumeType: vacTestTypeID}}, newer); err != nil {
		t.Fatalf("newer batch: err = %v, want nil", err)
	}
	if pcloud.calls() != 1 || pcloud.gotType != vacTestTypeID {
		t.Fatalf("cloud got %d call(s) with type %q, want 1 with %q", pcloud.calls(), pcloud.gotType, vacTestTypeID)
	}
}

// The RPC ends while the batch may still change the disk: the code must be
// non-final, so csi-resizer marks the change uncertain and calls again
// instead of rolling the PVC back without a call.
func TestControllerModifyVolumeEndedRequestIsNotFinal(t *ltesting.T) {
	pcloud := &modifyCloud{}
	svc := newModifyTestService(pcloud)
	svc.driverOptions.modifyVolumeRequestHandlerTimeout = ltime.Second

	ctx, cancel := lctx.WithTimeout(lctx.Background(), 20*ltime.Millisecond)
	defer cancel()

	_, err := svc.ControllerModifyVolume(ctx, modifyRequest(map[string]string{VolumeTypeKey: vacTestTypeID}))
	if got := lstt.Code(err); got != lcodes.DeadlineExceeded {
		t.Fatalf("code = %v (%v), want DeadlineExceeded", got, err)
	}
}

// A batch that waited for the resize lock still gets the full time for its
// own change: queued behind a long migration, it used to get only what the
// wait left, and gave up minutes before vServer finished.
func TestExecuteModifyVolumeGetsTheFullTimeAfterTheLock(t *ltesting.T) {
	pcloud := &modifyCloud{}
	svc := newModifyTestService(pcloud)

	unlock, err := svc.modifyVolumeManager.lockVolume(lctx.Background(), vacTestVolumeID)
	if err != nil {
		t.Fatalf("lockVolume() = %v", err)
	}

	gen, endBatch := svc.modifyVolumeManager.nextGeneration(vacTestVolumeID)
	defer endBatch()
	errs := make(chan error, 1)
	go func() {
		_, err := svc.executeModifyVolumeRequest(vacTestVolumeID, &modifyVolumeRequest{modifyDiskOptions: lscloud.ModifyDiskOptions{VolumeType: vacTestTypeID}}, gen)
		errs <- err
	}()

	const held = 300 * ltime.Millisecond
	ltime.Sleep(held)
	unlock()
	if err := <-errs; err != nil {
		t.Fatalf("executeModifyVolumeRequest() = %v, want nil", err)
	}

	pcloud.mu.Lock()
	left := pcloud.resizeTimeLeft
	pcloud.mu.Unlock()
	if left < DefaultTimeoutModifyChannel-held/2 {
		t.Fatalf("the change had %v to run after a %v wait for the lock, want about %v", left, held, DefaultTimeoutModifyChannel)
	}
}

func (s *modifyCloud) ExpandVolume(_ lctx.Context, _, pvolumeTypeID string, pnewSizeGiB uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.resizeCalls++
	s.gotType, s.gotSize = pvolumeTypeID, int64(pnewSizeGiB)
	return nil
}

func (s *modifyCloud) calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.resizeCalls
}

func expandRequest() *lcsi.ControllerExpandVolumeRequest {
	return &lcsi.ControllerExpandVolumeRequest{
		VolumeId:      vacTestVolumeID,
		CapacityRange: &lcsi.CapacityRange{RequiredBytes: 50 * createTestGiB},
	}
}

// An expand sends no type: the cloud keeps the type it reads at that moment.
// Sending the type read at the start of the RPC could undo a VAC change made
// in between.
func TestControllerExpandVolumeKeepsTheCurrentType(t *ltesting.T) {
	pcloud := &modifyCloud{}
	svc := newModifyTestService(pcloud)

	if _, err := svc.ControllerExpandVolume(lctx.Background(), expandRequest()); err != nil {
		t.Fatalf("ControllerExpandVolume() = %v, want nil", err)
	}
	if pcloud.resizeCalls != 1 || pcloud.gotType != "" || pcloud.gotSize != 50 {
		t.Fatalf("cloud got %d expand(s), type %q size %d GiB; want 1 with no type and 50 GiB", pcloud.resizeCalls, pcloud.gotType, pcloud.gotSize)
	}
}

// A type change of the volume holds its resize lock until vServer reports the
// new type; an expand that comes in meanwhile waits, then reads that type.
func TestControllerExpandVolumeWaitsForATypeChange(t *ltesting.T) {
	pcloud := &modifyCloud{}
	svc := newModifyTestService(pcloud)

	unlock, err := svc.modifyVolumeManager.lockVolume(lctx.Background(), vacTestVolumeID)
	if err != nil {
		t.Fatalf("lockVolume() = %v", err)
	}

	errs := make(chan error, 1)
	go func() {
		_, err := svc.ControllerExpandVolume(lctx.Background(), expandRequest())
		errs <- err
	}()

	ltime.Sleep(50 * ltime.Millisecond)
	if n := pcloud.calls(); n != 0 {
		t.Fatalf("expand reached the cloud %d time(s) while a type change held the lock, want 0", n)
	}

	unlock()
	if err := <-errs; err != nil {
		t.Fatalf("ControllerExpandVolume() = %v, want nil", err)
	}
	if n := pcloud.calls(); n != 1 {
		t.Fatalf("expand reached the cloud %d time(s) after the lock was released, want 1", n)
	}
}

// The wait is bounded by the RPC: csi-resizer retries, the cloud is not called.
func TestControllerExpandVolumeGivesUpWhenTheLockStaysBusy(t *ltesting.T) {
	pcloud := &modifyCloud{}
	svc := newModifyTestService(pcloud)

	unlock, err := svc.modifyVolumeManager.lockVolume(lctx.Background(), vacTestVolumeID)
	if err != nil {
		t.Fatalf("lockVolume() = %v", err)
	}
	defer unlock()

	ctx, cancel := lctx.WithTimeout(lctx.Background(), 50*ltime.Millisecond)
	defer cancel()

	if _, err := svc.ControllerExpandVolume(ctx, expandRequest()); err == nil {
		t.Fatal("ControllerExpandVolume() = nil, want an error while the lock is held")
	}
	if n := pcloud.calls(); n != 0 {
		t.Fatalf("expand reached the cloud %d time(s), want 0", n)
	}
}

// A request that finds a handler which already closed its window must not
// block on a send nobody receives: it starts a new handler.
func TestControllerModifyVolumeDoesNotBlockOnAClosedHandler(t *ltesting.T) {
	pcloud := &modifyCloud{}
	svc := newModifyTestService(pcloud)

	stale := newModifyVolumeRequestHandler(vacTestVolumeID, &modifyVolumeRequest{})
	close(stale.done)
	svc.modifyVolumeManager.requestHandlerMap.Store(vacTestVolumeID, stale)

	errs := make(chan error, 1)
	go func() {
		_, err := svc.ControllerModifyVolume(lctx.Background(), modifyRequest(map[string]string{VolumeTypeKey: vacTestTypeID}))
		errs <- err
	}()

	select {
	case err := <-errs:
		if err != nil {
			t.Fatalf("ControllerModifyVolume() = %v, want nil", err)
		}
	case <-ltime.After(2 * ltime.Second):
		t.Fatal("ControllerModifyVolume() still blocked on a handler that took no more requests")
	}
}

// vacCreateCloud resolves the StorageClass type and the VAC type to different
// IDs with different minimum sizes, so a test can tell which one CreateVolume
// used for the size check and for the create itself.
type vacCreateCloud struct {
	createHappyCloud

	gotCreateType string
}

func (vacCreateCloud) GetVolumeTypeIdByName(_, pname string) (string, lserr.IError) {
	switch pname {
	case vacTestTypeName:
		return vacTestTypeID, nil
	case vacTestSCName:
		return vacTestSCTypeID, nil
	}

	return pname, nil
}

func (vacCreateCloud) GetVolumeTypeById(pid string) (*lsentity.VolumeType, lserr.IError) {
	minSize := 20
	if pid == vacTestTypeID {
		minSize = 40
	}

	return &lsentity.VolumeType{VolumeType: &lsdkEntity.VolumeType{Id: pid, MinSize: minSize}}, nil
}

func (s *vacCreateCloud) EitherCreateResizeVolume(_ lctx.Context, preq lsdkVolumeV2.ICreateBlockVolumeRequest) (*lsentity.Volume, lserr.IError) {
	s.gotCreateType = preq.GetVolumeType()
	return lsentity.NewVolume(&lsdkEntity.Volume{Id: vacTestVolumeID, Size: uint64(preq.GetSize())}), nil
}

func vacCreateRequest(prequiredBytes int64, pmutable map[string]string) *lcsi.CreateVolumeRequest {
	req := createRequest(prequiredBytes)
	req.Parameters[VolumeTypeKey] = vacTestSCName
	req.MutableParameters = pmutable

	return req
}

func TestCreateVolumeUsesTheVACTypeID(t *ltesting.T) {
	pcloud := &vacCreateCloud{}
	svc, _ := newCreateTestService(pcloud)

	if _, err := svc.CreateVolume(lctx.Background(), vacCreateRequest(40*createTestGiB, map[string]string{VolumeTypeKey: vacTestTypeName})); err != nil {
		t.Fatalf("CreateVolume() = %v, want nil", err)
	}

	if pcloud.gotCreateType != vacTestTypeID {
		t.Fatalf("created with type %q, want the VAC type's ID %q", pcloud.gotCreateType, vacTestTypeID)
	}
}

// 30 GiB fits the StorageClass type (min 20) but not the VAC type (min 40):
// checking the StorageClass type would let IaaS reject the create instead.
func TestCreateVolumeChecksMinSizeOfTheVACType(t *ltesting.T) {
	pcloud := &vacCreateCloud{}
	svc, _ := newCreateTestService(pcloud)

	_, err := svc.CreateVolume(lctx.Background(), vacCreateRequest(30*createTestGiB, map[string]string{VolumeTypeKey: vacTestTypeName}))
	assertInvalidArgument(t, err)

	if pcloud.gotCreateType != "" {
		t.Fatalf("created with type %q, want no create", pcloud.gotCreateType)
	}
}

// A VAC naming a type the zone does not have is the user's mistake: an
// InvalidArgument before any create, not an IaaS error. That holds for any
// value that is not a vtype- ID, whatever its shape, as on the modify path.
func TestCreateVolumeRejectsAnUnknownVACType(t *ltesting.T) {
	for _, ptype := range []string{vacTestUnknownType, "nvme", "nvme-iops-5000"} {
		t.Run(ptype, func(t *ltesting.T) {
			pcloud := &vacCreateCloud{}
			svc, _ := newCreateTestService(pcloud)

			_, err := svc.CreateVolume(lctx.Background(), vacCreateRequest(40*createTestGiB, map[string]string{VolumeTypeKey: ptype}))
			assertInvalidArgument(t, err)

			if pcloud.gotCreateType != "" {
				t.Fatalf("created with type %q, want no create", pcloud.gotCreateType)
			}
		})
	}
}

// A bad VAC is refused before any IaaS call: the cloud here panics on use.
func TestCreateVolumeRejectsInvalidVAC(t *ltesting.T) {
	svc, _ := newCreateTestService(struct{ lscloud.Cloud }{})

	_, err := svc.CreateVolume(lctx.Background(), vacCreateRequest(40*createTestGiB, map[string]string{vacTestUnknownKey: "5000"}))
	assertInvalidArgument(t, err)
}

// withAnnotatedPVC swaps the PVC the create path reads for one carrying the
// volume-type annotation of the volume-modifier sidecar era.
func withAnnotatedPVC(psvc *controllerService) {
	client := lfake.NewSimpleClientset(&lcoreV1.PersistentVolumeClaim{
		ObjectMeta: lmetav1.ObjectMeta{
			Namespace: createTestPvcNamespace,
			Name:      createTestPvcName,
			Annotations: map[string]string{
				lsconst.VngCloudCsiDriverNameAnnotation + "/" + lsconst.VolumeTypeAnnotation: vacTestAnnotType,
			},
		},
	})
	psvc.k8sClient = lsk8s.NewKubernetes(client, lk8srecord.NewFakeRecorder(20))
}

// A PVC can keep the old annotation (a StatefulSet template from the sidecar
// days) and name a VAC too. The disk must be the VAC's type: csi-provisioner
// records the VAC as applied, so csi-resizer would never fix a mismatch.
func TestCreateVolumeVACTypeWinsOverTheVolumeTypeAnnotation(t *ltesting.T) {
	pcloud := &vacCreateCloud{}
	svc, _ := newCreateTestService(pcloud)
	withAnnotatedPVC(svc)

	if _, err := svc.CreateVolume(lctx.Background(), vacCreateRequest(40*createTestGiB, map[string]string{VolumeTypeKey: vacTestTypeName})); err != nil {
		t.Fatalf("CreateVolume() = %v, want nil", err)
	}

	if pcloud.gotCreateType != vacTestTypeID {
		t.Fatalf("created with type %q, want the VAC type's ID %q", pcloud.gotCreateType, vacTestTypeID)
	}
}

// Without a VAC the annotation keeps working as before.
func TestCreateVolumeKeepsTheVolumeTypeAnnotationWithoutVAC(t *ltesting.T) {
	pcloud := &vacCreateCloud{}
	svc, _ := newCreateTestService(pcloud)
	withAnnotatedPVC(svc)

	if _, err := svc.CreateVolume(lctx.Background(), vacCreateRequest(40*createTestGiB, nil)); err != nil {
		t.Fatalf("CreateVolume() = %v, want nil", err)
	}

	if pcloud.gotCreateType != vacTestAnnotType {
		t.Fatalf("created with type %q, want the annotation's %q", pcloud.gotCreateType, vacTestAnnotType)
	}
}

// A volume vServer no longer has: NotFound, as aws-ebs-csi-driver answers,
// instead of Internal, so the PVC event says what is wrong. csi-resizer
// treats both as final and retries with backoff.
func TestControllerModifyVolumeMissingVolumeIsNotFound(t *ltesting.T) {
	tcs := []struct {
		name   string
		pcloud *modifyCloud
		params map[string]string
	}{
		// A type name is resolved in the volume's zone: one GetVolume first.
		{"type name", &modifyCloud{volumeMissing: true}, map[string]string{VolumeTypeKey: vacTestTypeName}},
		// A type ID goes straight to the cloud, which reads the volume.
		{"type ID", &modifyCloud{resizeErr: lfmt.Errorf("%w: gone", lscloud.ErrVolumeNotFound)}, map[string]string{VolumeTypeKey: vacTestTypeID}},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *ltesting.T) {
			svc := newModifyTestService(tc.pcloud)

			_, err := svc.ControllerModifyVolume(lctx.Background(), modifyRequest(tc.params))
			if got := lstt.Code(err); got != lcodes.NotFound {
				t.Fatalf("code = %v (%v), want NotFound", got, err)
			}
		})
	}
}

func TestControllerExpandVolumeMissingVolumeIsNotFound(t *ltesting.T) {
	svc := newModifyTestService(&modifyCloud{volumeMissing: true})

	_, err := svc.ControllerExpandVolume(lctx.Background(), expandRequest())
	if got := lstt.Code(err); got != lcodes.NotFound {
		t.Fatalf("code = %v (%v), want NotFound", got, err)
	}
}

func (m *modifyVolumeManager) entries() int {
	m.mu.Lock()
	defer m.mu.Unlock()

	return len(m.volumes)
}

// The lock and batch number of a volume go away with their last user: the
// controller does not keep one entry for every volume it ever resized.
func TestModifyVolumeManagerDropsAnEntryWithItsLastUser(t *ltesting.T) {
	pcloud := &modifyCloud{}
	svc := newModifyTestService(pcloud)
	m := svc.modifyVolumeManager

	if _, err := svc.ControllerModifyVolume(lctx.Background(), modifyRequest(map[string]string{VolumeTypeKey: vacTestTypeID})); err != nil {
		t.Fatalf("ControllerModifyVolume() = %v, want nil", err)
	}
	if _, err := svc.ControllerExpandVolume(lctx.Background(), expandRequest()); err != nil {
		t.Fatalf("ControllerExpandVolume() = %v, want nil", err)
	}
	if n := m.entries(); n != 0 {
		t.Fatalf("%d entries left after modify and expand, want 0", n)
	}

	// A wait for the lock that gives up drops its hold too.
	unlock, err := m.lockVolume(lctx.Background(), vacTestVolumeID)
	if err != nil {
		t.Fatalf("lockVolume() = %v", err)
	}
	ctx, cancel := lctx.WithTimeout(lctx.Background(), 20*ltime.Millisecond)
	defer cancel()
	if _, err := m.lockVolume(ctx, vacTestVolumeID); err == nil {
		t.Fatal("lockVolume() = nil while the lock is held, want an error")
	}
	unlock()
	if n := m.entries(); n != 0 {
		t.Fatalf("%d entries left after a given-up wait, want 0", n)
	}
}

// While a batch holds its number the entry stays, even with no one on the
// lock: a newer batch must still compare against it, not against a fresh
// entry that restarts the numbering.
func TestModifyVolumeManagerKeepsTheNumberingWhileABatchIsOpen(t *ltesting.T) {
	m := newModifyVolumeManager()

	older, endOlder := m.nextGeneration(vacTestVolumeID)
	unlock, err := m.lockVolume(lctx.Background(), vacTestVolumeID)
	if err != nil {
		t.Fatalf("lockVolume() = %v", err)
	}
	unlock()

	newer, endNewer := m.nextGeneration(vacTestVolumeID)
	if newer == older || m.isLatestGeneration(vacTestVolumeID, older) {
		t.Fatalf("older %d, newer %d: the older batch still counts as the newest", older, newer)
	}
	endOlder()
	if !m.isLatestGeneration(vacTestVolumeID, newer) {
		t.Fatal("the newer batch stopped being the newest when the older ended")
	}
	endNewer()
	if n := m.entries(); n != 0 {
		t.Fatalf("%d entries left after both batches ended, want 0", n)
	}
}

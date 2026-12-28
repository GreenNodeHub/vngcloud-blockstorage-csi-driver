package cloud

import (
	lctx "context"
	"encoding/json"
	lerrors "errors"
	lfmt "fmt"
	lio "io"
	lhttp "net/http"
	lhttptest "net/http/httptest"
	lstr "strings"
	lsync "sync"
	ltesting "testing"

	lsdkVolumeV2 "github.com/vngcloud/vngcloud-go-sdk/v2/vngcloud/services/volume/v2"
)

const testTypeOtherZone = "vtype-other-zone"

// fakeVServer is a vServer with one volume. It answers the IAM token, the list
// by name, the GET of the volume and of a volume type, and the resize, which
// it applies at once. It records every resize: the path carries the volume
// ID, the body the new type.
type fakeVServer struct {
	mu         lsync.Mutex
	size       int
	volumeType string
	status     string
	serverID   string
	// ignoreResize accepts a resize (202) but leaves the volume as it was,
	// the way an asynchronous change that failed on vServer looks.
	ignoreResize bool
	// resizeStatus, when set, is the HTTP status every resize fails with.
	resizeStatus int
	// missingType is a volume type ID the GET answers as not found.
	missingType string
	// volumeMissing makes the GET of the volume answer not found.
	volumeMissing bool
	resizes       []string // path + " " + body
	migrates      []string
}

func newFakeVServer(pvolumeType, pstatus string) *fakeVServer {
	return &fakeVServer{size: 20, volumeType: pvolumeType, status: pstatus}
}

func (s *fakeVServer) volumeJSON() string {
	return lfmt.Sprintf(`{"uuid":%q,"name":"pvc-1","size":%d,"status":%q,"volumeTypeId":%q,"serverId":%q}`,
		testVolumeId, s.size, s.status, s.volumeType, s.serverID)
}

func (s *fakeVServer) ServeHTTP(w lhttp.ResponseWriter, r *lhttp.Request) {
	w.Header().Set("Content-Type", "application/json")

	s.mu.Lock()
	defer s.mu.Unlock()

	switch {
	case lstr.HasSuffix(r.URL.Path, "/auth/token"):
		_, _ = lfmt.Fprint(w, `{"access_token":"token","expires_in":3600,"token_type":"Bearer"}`)
	case r.Method == lhttp.MethodGet && lstr.HasSuffix(r.URL.Path, "/volumes"):
		_, _ = lfmt.Fprintf(w, `{"page":1,"pageSize":10,"totalPage":1,"totalItem":1,"listData":[%s]}`, s.volumeJSON())
	case r.Method == lhttp.MethodGet && lstr.HasSuffix(r.URL.Path, "/volumes/"+testVolumeId):
		if s.volumeMissing {
			w.WriteHeader(lhttp.StatusNotFound)
			_, _ = lfmt.Fprintf(w, `{"message":"Cannot get volume with id %s"}`, testVolumeId)
			return
		}
		_, _ = lfmt.Fprintf(w, `{"data":%s}`, s.volumeJSON())
	case r.Method == lhttp.MethodGet && lstr.Contains(r.URL.Path, "/volume_types/"):
		id := r.URL.Path[lstr.LastIndex(r.URL.Path, "/")+1:]
		if id == s.missingType {
			w.WriteHeader(lhttp.StatusNotFound)
			_, _ = lfmt.Fprintf(w, `{"message":"Cannot get volume type with id %s"}`, id)
			return
		}
		zone := "zone-nvme"
		if id == testTypeOtherZone {
			zone = "zone-ssd"
		}
		_, _ = lfmt.Fprintf(w, `{"volumeTypes":[{"id":%q,"zoneId":%q,"minSize":1}]}`, id, zone)
	case r.Method == lhttp.MethodPut && lstr.HasSuffix(r.URL.Path, "/resize"):
		body, _ := lio.ReadAll(r.Body)
		s.resizes = append(s.resizes, r.URL.Path+" "+string(body))
		if s.resizeStatus != 0 {
			w.WriteHeader(s.resizeStatus)
			_, _ = lfmt.Fprint(w, `{"message":"refused"}`)
			return
		}

		var req struct {
			NewSize      int    `json:"newSize"`
			VolumeTypeID string `json:"newVolumeTypeId"`
		}
		_ = json.Unmarshal(body, &req)
		if !s.ignoreResize {
			s.size, s.volumeType = req.NewSize, req.VolumeTypeID
		}

		w.WriteHeader(lhttp.StatusAccepted)
		_, _ = lfmt.Fprintf(w, `{"data":%s}`, s.volumeJSON())
	case lstr.HasSuffix(r.URL.Path, "/change-device-type"):
		s.migrates = append(s.migrates, r.URL.Path)
		w.WriteHeader(lhttp.StatusInternalServerError)
	default:
		w.WriteHeader(lhttp.StatusNotFound)
	}
}

func (s *fakeVServer) gotMigrates() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]string(nil), s.migrates...)
}

func (s *fakeVServer) gotResizes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]string(nil), s.resizes...)
}

func newFakeVServerCloud(t *ltesting.T, pfake *fakeVServer) Cloud {
	t.Helper()

	srv := lhttptest.NewServer(pfake)
	t.Cleanup(srv.Close)

	prev := DefaultPortalLookup
	DefaultPortalLookup = new(portalLookupStub).lookup
	t.Cleanup(func() { DefaultPortalLookup = prev })

	c, err := NewCloud(srv.URL+"/", srv.URL+"/", "client-id", "client-secret", fakeMetadataService{})
	if err != nil {
		t.Fatalf("NewCloud() = %v", err)
	}

	return c
}

// A CreateVolume retry can find the disk of an earlier attempt that never
// returned. If the request now names another type - a VolumeAttributesClass
// changed while the PVC was Pending - the disk is resized in place, by its
// ID (with the arguments swapped the resize went to /volumes/<type-id>), and
// the answer is the volume as vServer reports it once the change is done.
func TestEitherCreateResizeVolumeResizesTheExistingVolumeByItsID(t *ltesting.T) {
	fake := newFakeVServer(testTypeSource, "AVAILABLE")
	c := newFakeVServerCloud(t, fake)

	vol, ierr := c.EitherCreateResizeVolume(lctx.Background(), lsdkVolumeV2.NewCreateBlockVolumeRequest("pvc-1", testTypeTarget, 30))
	if ierr != nil {
		t.Fatalf("EitherCreateResizeVolume() = %v, want nil", ierr.GetError())
	}

	resizes := fake.gotResizes()
	if len(resizes) != 1 {
		t.Fatalf("resizes = %q, want exactly one", resizes)
	}
	if !lstr.Contains(resizes[0], "/volumes/"+testVolumeId+"/resize ") {
		t.Fatalf("resize %q does not go to the existing volume's ID %s", resizes[0], testVolumeId)
	}
	if !lstr.Contains(resizes[0], testTypeTarget) {
		t.Fatalf("resize %q does not carry the new volume type %s", resizes[0], testTypeTarget)
	}
	if vol == nil || vol.Volume == nil || vol.VolumeTypeID != testTypeTarget || vol.Size != 30 {
		t.Fatalf("EitherCreateResizeVolume() = %+v, want the volume with type %s and size 30", vol, testTypeTarget)
	}
}

// The disk already is what the request asks for: return it, no resize.
func TestEitherCreateResizeVolumeReturnsTheExistingVolumeWhenItMatches(t *ltesting.T) {
	fake := newFakeVServer(testTypeTarget, "AVAILABLE")
	c := newFakeVServerCloud(t, fake)

	vol, ierr := c.EitherCreateResizeVolume(lctx.Background(), lsdkVolumeV2.NewCreateBlockVolumeRequest("pvc-1", testTypeTarget, 20))
	if ierr != nil {
		t.Fatalf("EitherCreateResizeVolume() = %v, want nil", ierr.GetError())
	}
	if vol == nil || vol.Volume == nil || vol.Id != testVolumeId {
		t.Fatalf("EitherCreateResizeVolume() = %+v, want the existing volume %s", vol, testVolumeId)
	}
	if resizes := fake.gotResizes(); len(resizes) != 0 {
		t.Fatalf("resizes = %q, want none", resizes)
	}
}

// vServer only migrates a detached volume into another volume type zone (the
// disk family, ssd or nvme) and answers a resize of an attached one with
// "New volume type must be same zone". The driver says why without that call.
func TestResizeOrModifyDiskRefusesAnotherZoneForAnAttachedVolume(t *ltesting.T) {
	fake := newFakeVServer(testTypeSource, "IN-USE")
	c := newFakeVServerCloud(t, fake)

	_, err := c.ResizeOrModifyDisk(lctx.Background(), testVolumeId, 0, &ModifyDiskOptions{VolumeType: testTypeOtherZone})
	if !lerrors.Is(err, ErrVolumeMustBeDetached) {
		t.Fatalf("ResizeOrModifyDisk() = %v, want ErrVolumeMustBeDetached", err)
	}
	if resizes := fake.gotResizes(); len(resizes) != 0 {
		t.Fatalf("resizes = %q, want none", resizes)
	}
}

// vServer accepts the resize (202) and then does not get there: the retry
// must not report the volume as created with the size and type asked for.
func TestEitherCreateResizeVolumeFailsWhenTheVolumeDoesNotReachTheTarget(t *ltesting.T) {
	fake := newFakeVServer(testTypeSource, "AVAILABLE")
	fake.ignoreResize = true
	c := newFakeVServerCloud(t, fake)

	vol, ierr := c.EitherCreateResizeVolume(lctx.Background(), lsdkVolumeV2.NewCreateBlockVolumeRequest("pvc-1", testTypeTarget, 30))
	if ierr == nil {
		t.Fatalf("EitherCreateResizeVolume() = %+v, nil error; want an error for a volume still on %s", vol, testTypeSource)
	}
	// The PVC event carries the message: an empty one hides the cause.
	if ierr.GetMessage() == "" {
		t.Fatalf("EitherCreateResizeVolume() error %v has an empty message", ierr.GetError())
	}
}

// IaaS can report a detached volume as AVAILABLE with the VmId of its last
// server. That volume is detached: it goes to the migration, not to
// ErrVolumeMustBeDetached, which would hold the change forever.
func TestResizeOrModifyDiskMigratesAnAvailableVolumeWithAStaleVmId(t *ltesting.T) {
	fake := newFakeVServer(testTypeSource, "AVAILABLE")
	fake.serverID = "ins-stale"
	c := newFakeVServerCloud(t, fake)

	_, err := c.ResizeOrModifyDisk(lctx.Background(), testVolumeId, 0, &ModifyDiskOptions{VolumeType: testTypeOtherZone})
	if lerrors.Is(err, ErrVolumeMustBeDetached) {
		t.Fatalf("ResizeOrModifyDisk() = %v, want the migration to be tried", err)
	}
	if migrates := fake.gotMigrates(); len(migrates) != 1 {
		t.Fatalf("migrates = %q, want one", migrates)
	}
}

// A failed resize on a CreateVolume retry keeps the IaaS status, so the PVC
// event and the metric name the real reason instead of "unknown".
func TestEitherCreateResizeVolumeKeepsTheIaaSErrorClass(t *ltesting.T) {
	fake := newFakeVServer(testTypeSource, "AVAILABLE")
	fake.resizeStatus = lhttp.StatusForbidden
	c := newFakeVServerCloud(t, fake)

	_, ierr := c.EitherCreateResizeVolume(lctx.Background(), lsdkVolumeV2.NewCreateBlockVolumeRequest("pvc-1", testTypeTarget, 30))
	if ierr == nil {
		t.Fatal("EitherCreateResizeVolume() = nil error, want the refused resize")
	}
	if got := Classify(ierr).Reason; got != ReasonIaaSPermissionDenied {
		t.Fatalf("Classify() reason = %q, want %q", got, ReasonIaaSPermissionDenied)
	}
}

// A vtype- ID that does not exist is the user's mistake: ErrInvalidArgument,
// which the modify path turns into InvalidArgument, so csi-resizer marks the
// change infeasible instead of retrying it against the project's API quota.
func TestResizeOrModifyDiskRejectsAnUnknownTypeID(t *ltesting.T) {
	const missing = "vtype-does-not-exist"
	fake := newFakeVServer(testTypeSource, "IN-USE")
	fake.missingType = missing
	c := newFakeVServerCloud(t, fake)

	_, err := c.ResizeOrModifyDisk(lctx.Background(), testVolumeId, 0, &ModifyDiskOptions{VolumeType: missing})
	if !lerrors.Is(err, ErrInvalidArgument) {
		t.Fatalf("ResizeOrModifyDisk() = %v, want ErrInvalidArgument", err)
	}
	if resizes := fake.gotResizes(); len(resizes) != 0 {
		t.Fatalf("resizes = %q, want none", resizes)
	}
}

// The volume's own type gone from the catalog is not the target's fault: the
// change stays retryable instead of being marked infeasible.
func TestResizeOrModifyDiskKeepsAMissingCurrentTypeRetryable(t *ltesting.T) {
	fake := newFakeVServer(testTypeSource, "AVAILABLE")
	fake.missingType = testTypeSource
	c := newFakeVServerCloud(t, fake)

	_, err := c.ResizeOrModifyDisk(lctx.Background(), testVolumeId, 0, &ModifyDiskOptions{VolumeType: testTypeTarget})
	if err == nil || lerrors.Is(err, ErrInvalidArgument) {
		t.Fatalf("ResizeOrModifyDisk() = %v, want a retryable error", err)
	}
}

// A volume vServer no longer has is reported as such: ErrVolumeNotFound,
// which the modify path turns into NotFound, as aws-ebs-csi-driver does. The
// IaaS error stays reachable for classification.
func TestResizeOrModifyDiskReportsAMissingVolume(t *ltesting.T) {
	fake := newFakeVServer(testTypeSource, "AVAILABLE")
	fake.volumeMissing = true
	c := newFakeVServerCloud(t, fake)

	_, err := c.ResizeOrModifyDisk(lctx.Background(), testVolumeId, 0, &ModifyDiskOptions{VolumeType: testTypeTarget})
	if !lerrors.Is(err, ErrVolumeNotFound) {
		t.Fatalf("ResizeOrModifyDisk() = %v, want ErrVolumeNotFound", err)
	}
	if _, ok := asIaaSError(err); !ok {
		t.Fatalf("ResizeOrModifyDisk() = %v, want the IaaS error kept", err)
	}
	if resizes := fake.gotResizes(); len(resizes) != 0 {
		t.Fatalf("resizes = %q, want none", resizes)
	}
}

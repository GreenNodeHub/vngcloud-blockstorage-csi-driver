package cloud

import (
	lfmt "fmt"
	lio "io"
	lhttp "net/http"
	lhttptest "net/http/httptest"
	lstr "strings"
	lsync "sync"
	ltesting "testing"

	lsdkVolumeV2 "github.com/vngcloud/vngcloud-go-sdk/v2/vngcloud/services/volume/v2"
)

// fakeVServer answers the three calls EitherCreateResizeVolume makes when a
// volume of the requested name already exists: the IAM token, the list by
// name, and the resize. It records the path of the resize, which carries the
// volume ID, and the body, which carries the new volume type.
type fakeVServer struct {
	mu         lsync.Mutex
	resizePath string
	resizeBody string
}

func (s *fakeVServer) ServeHTTP(w lhttp.ResponseWriter, r *lhttp.Request) {
	w.Header().Set("Content-Type", "application/json")

	switch {
	case lstr.HasSuffix(r.URL.Path, "/auth/token"):
		_, _ = lfmt.Fprint(w, `{"access_token":"token","expires_in":3600,"token_type":"Bearer"}`)
	case r.Method == lhttp.MethodGet && lstr.HasSuffix(r.URL.Path, "/volumes"):
		_, _ = lfmt.Fprintf(w, `{"page":1,"pageSize":10,"totalPage":1,"totalItem":1,"listData":[`+
			`{"uuid":%q,"name":"pvc-1","size":20,"status":"AVAILABLE","volumeTypeId":%q}]}`,
			testVolumeId, testTypeSource)
	case r.Method == lhttp.MethodPut && lstr.HasSuffix(r.URL.Path, "/resize"):
		body, _ := lio.ReadAll(r.Body)

		s.mu.Lock()
		s.resizePath, s.resizeBody = r.URL.Path, string(body)
		s.mu.Unlock()

		w.WriteHeader(lhttp.StatusAccepted)
		_, _ = lfmt.Fprintf(w, `{"data":{"uuid":%q,"name":"pvc-1","size":20,"status":"AVAILABLE","volumeTypeId":%q}}`,
			testVolumeId, testTypeTarget)
	default:
		w.WriteHeader(lhttp.StatusNotFound)
	}
}

// A CreateVolume retry can find the disk of an earlier attempt that never
// returned. If the request now names another type - a VolumeAttributesClass
// changed while the PVC was Pending - the disk is resized in place. The volume
// ID must be the one in the URL: with the arguments swapped, the resize went
// to /volumes/<type-id>/resize and failed on every retry.
func TestEitherCreateResizeVolumeResizesTheExistingVolumeByItsID(t *ltesting.T) {
	fake := new(fakeVServer)
	srv := lhttptest.NewServer(fake)
	defer srv.Close()

	prev := DefaultPortalLookup
	DefaultPortalLookup = new(portalLookupStub).lookup
	t.Cleanup(func() { DefaultPortalLookup = prev })

	c, err := NewCloud(srv.URL+"/", srv.URL+"/", "client-id", "client-secret", fakeMetadataService{})
	if err != nil {
		t.Fatalf("NewCloud() = %v", err)
	}

	req := lsdkVolumeV2.NewCreateBlockVolumeRequest("pvc-1", testTypeTarget, 20)
	if _, ierr := c.EitherCreateResizeVolume(req); ierr != nil {
		t.Fatalf("EitherCreateResizeVolume() = %v, want nil", ierr.GetError())
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()

	if !lstr.HasSuffix(fake.resizePath, "/volumes/"+testVolumeId+"/resize") {
		t.Fatalf("resize went to %q, want the existing volume's ID %s in the path", fake.resizePath, testVolumeId)
	}
	if !lstr.Contains(fake.resizeBody, testTypeTarget) {
		t.Fatalf("resize body %q does not carry the new volume type %s", fake.resizeBody, testTypeTarget)
	}
}

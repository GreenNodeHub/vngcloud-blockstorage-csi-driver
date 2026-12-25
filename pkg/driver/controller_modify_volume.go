package driver

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"k8s.io/klog/v2"

	"github.com/vngcloud/vngcloud-blockstorage-csi-driver/pkg/cloud"
)

// errModifySuperseded: a newer batch of modify requests for the volume was
// formed while this one waited for the resize lock. The newer one carries the
// type wanted now; applying the older one after it would leave the disk on a
// type the PVC no longer asks for. csi-resizer retries with the PVC's current
// class.
var errModifySuperseded = errors.New("a newer modify request for the volume superseded this one")

type modifyVolumeManager struct {
	requestHandlerMap sync.Map
	// resizeLocks holds one chan struct{} (capacity 1) per volume: a resize
	// (ControllerExpandVolume), a type change (an executed
	// ControllerModifyVolume) and a sidecar type change
	// (ModifyVolumeProperties) of the same volume never run at once, so an
	// expand reads the volume type only after a type change has settled.
	resizeLocks sync.Map
	// generations holds one *atomic.Uint64 per volume: the number of the
	// newest batch of modify requests. Waiters on the lock are not served in
	// order, so a batch checks it still is the newest once it has the lock.
	generations sync.Map
}

// nextGeneration numbers a new batch of modify requests for the volume.
func (m *modifyVolumeManager) nextGeneration(volumeID string) uint64 {
	v, _ := m.generations.LoadOrStore(volumeID, new(atomic.Uint64))
	return v.(*atomic.Uint64).Add(1)
}

// isLatestGeneration reports whether no batch newer than gen was formed.
func (m *modifyVolumeManager) isLatestGeneration(volumeID string, gen uint64) bool {
	v, ok := m.generations.Load(volumeID)
	return ok && v.(*atomic.Uint64).Load() == gen
}

// lockVolume waits for the resize lock of a volume, or for ctx. The returned
// func releases it.
func (m *modifyVolumeManager) lockVolume(ctx context.Context, volumeID string) (func(), error) {
	v, _ := m.resizeLocks.LoadOrStore(volumeID, make(chan struct{}, 1))
	lock := v.(chan struct{})

	select {
	case lock <- struct{}{}:
		return func() { <-lock }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func newModifyVolumeManager() *modifyVolumeManager {
	return &modifyVolumeManager{
		requestHandlerMap: sync.Map{},
	}
}

type modifyVolumeResponse struct {
	volumeSize int64
	err        error
}

type modifyVolumeRequest struct {
	newSize           int64
	modifyDiskOptions cloud.ModifyDiskOptions
	// Channel for sending the response to the request caller
	responseChan chan modifyVolumeResponse
}

func (s *controllerService) modifyVolumeWithCoalescing(ctx context.Context, volume string, options *cloud.ModifyDiskOptions) error {
	responseChan := make(chan modifyVolumeResponse)
	request := modifyVolumeRequest{
		modifyDiskOptions: *options,
		responseChan:      responseChan,
	}

	// Intentionally not pass in context as we deal with context locally in this method
	s.addModifyVolumeRequest(volume, &request) //nolint:contextcheck

	select {
	case response := <-responseChan:
		if response.err != nil {
			if errors.Is(response.err, cloud.ErrInvalidArgument) {
				return status.Errorf(codes.InvalidArgument, "Could not modify volume %q: %v", volume, response.err)
			}
			// Not InvalidArgument: csi-resizer keeps retrying, and the retry
			// after the pod stops (volume detached) does the migration.
			if errors.Is(response.err, cloud.ErrVolumeMustBeDetached) {
				return status.Errorf(codes.FailedPrecondition, "Could not modify volume %q: %v", volume, response.err)
			}
			return status.Errorf(codes.Internal, "Could not modify volume %q: %v", volume, response.err)
		}
	case <-ctx.Done():
		// The batch goes on in its own goroutine and may still change the
		// disk. A non-final code makes csi-resizer mark the change uncertain:
		// it keeps the PVC on this target and calls the driver again until it
		// ends, rather than switching to a new class while the disk may still
		// be moving to this one.
		return status.Errorf(codes.DeadlineExceeded, "Could not modify volume %q: the request ended while the change may still be in progress", volume)
	}

	return nil
}

// When a new request comes in, we look up requestHandlerMap using the volume ID of the request.
// If there's no ModifyVolumeRequestHandler for the volume, meaning that there’s no inflight requests for the volume, we will start a goroutine
// for the volume calling processModifyVolumeRequests method, and ModifyVolumeRequestHandler for the volume will be added to requestHandlerMap.
// If there’s ModifyVolumeRequestHandler for the volume, meaning that there is inflight request(s) for the volume, we will send the new request
// to the goroutine for the volume via the receiving channel.
// Note that each volume with inflight requests has their own goroutine which follows timeout schedule of their own.
func (s *controllerService) addModifyVolumeRequest(volumeID string, r *modifyVolumeRequest) {
	for {
		requestHandler := newModifyVolumeRequestHandler(volumeID, r)
		handler, loaded := s.modifyVolumeManager.requestHandlerMap.LoadOrStore(volumeID, requestHandler)
		if !loaded {
			responseChans := []chan modifyVolumeResponse{r.responseChan}
			go s.processModifyVolumeRequests(&requestHandler, responseChans)
			return
		}

		// The handler may have closed its window between the lookup and the
		// send: then nobody receives, and a plain send blocked forever.
		h := handler.(modifyVolumeRequestHandler)
		select {
		case h.requestChan <- r:
			return
		case <-h.done:
			s.modifyVolumeManager.requestHandlerMap.CompareAndDelete(volumeID, h)
		}
	}
}

func newModifyVolumeRequestHandler(volumeID string, request *modifyVolumeRequest) modifyVolumeRequestHandler {
	requestChan := make(chan *modifyVolumeRequest)
	return modifyVolumeRequestHandler{
		requestChan:   requestChan,
		done:          make(chan struct{}),
		mergedRequest: request,
		volumeID:      volumeID,
	}
}

type modifyVolumeRequestHandler struct {
	volumeID string
	// Merged request from the requests that have been accepted for the volume
	mergedRequest *modifyVolumeRequest
	// Channel for sending requests to the goroutine for the volume
	requestChan chan *modifyVolumeRequest
	// Closed once the handler takes no more requests
	done chan struct{}
}

func (s *controllerService) processModifyVolumeRequests(h *modifyVolumeRequestHandler, responseChans []chan modifyVolumeResponse) {
	klog.V(4).InfoS("Start processing ModifyVolumeRequest for ", "volume ID", h.volumeID)
	process := func(req *modifyVolumeRequest) {
		if err := h.validateModifyVolumeRequest(req); err != nil {
			req.responseChan <- modifyVolumeResponse{err: err}
		} else {
			h.mergeModifyVolumeRequest(req)
			responseChans = append(responseChans, req.responseChan)
		}
	}

	for {
		select {
		case req := <-h.requestChan:
			process(req)
		case <-time.After(s.driverOptions.modifyVolumeRequestHandlerTimeout):
			s.modifyVolumeManager.requestHandlerMap.Delete(h.volumeID)
			// At this point, no new requests can come in on the request channel because it has been removed from the map
			// However, the request channel may still have requests waiting on it
			// Thus, process any requests still waiting in the channel
			for loop := true; loop; {
				select {
				case req := <-h.requestChan:
					process(req)
				default:
					loop = false
				}
			}
			close(h.done)
			gen := s.modifyVolumeManager.nextGeneration(h.volumeID)
			actualSizeGiB, err := s.executeModifyVolumeRequest(h.volumeID, h.mergedRequest, gen)
			for _, c := range responseChans {
				select {
				case c <- modifyVolumeResponse{volumeSize: actualSizeGiB, err: err}:
				default:
					klog.V(6).InfoS("Ignoring response channel because it has no receiver", "volumeID", h.volumeID)
				}
			}
			return
		}
	}
}

// This function validates the new request against the merged request for the volume.
// If the new request has a volume property that's already included in the merged request and its value is different from that in the merged request,
// this function will return an error and the new request will be rejected.
func (h *modifyVolumeRequestHandler) validateModifyVolumeRequest(r *modifyVolumeRequest) error {
	if r.newSize != 0 && h.mergedRequest.newSize != 0 && r.newSize != h.mergedRequest.newSize {
		return fmt.Errorf("Different size was requested by a previous request. Current: %d, Requested: %d", h.mergedRequest.newSize, r.newSize)
	}
	if r.modifyDiskOptions.VolumeType != "" && h.mergedRequest.modifyDiskOptions.VolumeType != "" && r.modifyDiskOptions.VolumeType != h.mergedRequest.modifyDiskOptions.VolumeType {
		return fmt.Errorf("Different volume type was requested by a previous request. Current: %s, Requested: %s", h.mergedRequest.modifyDiskOptions.VolumeType, r.modifyDiskOptions.VolumeType)
	}
	return nil
}

func (h *modifyVolumeRequestHandler) mergeModifyVolumeRequest(r *modifyVolumeRequest) {
	if r.newSize != 0 {
		h.mergedRequest.newSize = r.newSize
	}
	if r.modifyDiskOptions.VolumeType != "" {
		h.mergedRequest.modifyDiskOptions.VolumeType = r.modifyDiskOptions.VolumeType
	}
}

func (s *controllerService) executeModifyVolumeRequest(volumeID string, req *modifyVolumeRequest, gen uint64) (int64, error) {
	// This context used to be created and thrown away (`_, cancel := ...`), so
	// DefaultTimeoutModifyChannel had no effect at all. It is now passed down.
	// The caller's ctx is deliberately not used, because one request here may
	// have been coalesced from several callers; aws-ebs-csi-driver does exactly
	// the same in its executeModifyVolumeRequest, except with 15s instead of 10
	// minutes.
	//
	// The wait for the resize lock has its own deadline: a batch that queued
	// behind a long migration still gets the full time for its own change,
	// instead of what the wait left of it.
	lockCtx, cancelLock := context.WithTimeout(context.Background(), DefaultTimeoutModifyChannel)
	defer cancelLock()

	unlock, err := s.modifyVolumeManager.lockVolume(lockCtx, volumeID)
	if err != nil {
		return 0, err
	}
	defer unlock()

	if !s.modifyVolumeManager.isLatestGeneration(volumeID, gen) {
		klog.InfoS("Skipping a modify request superseded by a newer one", "volumeID", volumeID, "volumeType", req.modifyDiskOptions.VolumeType)
		return 0, errModifySuperseded
	}

	ctx, cancel := context.WithTimeout(context.Background(), DefaultTimeoutModifyChannel)
	defer cancel()

	actualSizeGiB, err := s.cloud.ResizeOrModifyDisk(ctx, volumeID, req.newSize, &req.modifyDiskOptions)
	if err != nil {
		klog.ErrorS(err, "Failed to modify volume", "volumeID", volumeID)
		return 0, err
	} else {
		return actualSizeGiB, nil
	}
}

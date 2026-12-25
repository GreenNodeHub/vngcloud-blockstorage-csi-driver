package cloud

import (
	lerr "errors"

	lserr "github.com/vngcloud/vngcloud-blockstorage-csi-driver/pkg/cloud/errors"
)

var (
	ErrDeviceVolumeIdNotFound = lerr.New("device volume id not found")
	ErrInvalidArgument        = lerr.New("invalid argument")
	ErrSnapshotNotFound       = lerr.New("snapshot not found")
	// ErrVolumeNotFound: vServer has no such volume (any more).
	ErrVolumeNotFound = lerr.New("volume not found")
	// ErrVolumeMustBeDetached: the change needs a migration, which vServer
	// only runs on a detached volume.
	ErrVolumeMustBeDetached = lerr.New("volume must be detached")
)

// iaasError carries an IaaS error through a function that returns a plain
// error, so a caller can still classify it (status code, SDK error code).
// Error and Unwrap give the same text and chain as GetError alone.
type iaasError struct {
	lserr.IError
}

func (e iaasError) Error() string {
	if err := e.GetError(); err != nil {
		return err.Error()
	}
	return e.GetMessage()
}

func (e iaasError) Unwrap() error { return e.GetError() }

// asIaaSError returns the IaaS error behind perr, if there is one.
func asIaaSError(perr error) (lserr.IError, bool) {
	var ie iaasError
	if lerr.As(perr, &ie) {
		return ie.IError, true
	}
	return nil, false
}

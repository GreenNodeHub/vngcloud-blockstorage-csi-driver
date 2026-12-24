package cloud

import (
	lerr "errors"
)

var (
	ErrDeviceVolumeIdNotFound = lerr.New("device volume id not found")
	ErrInvalidArgument        = lerr.New("invalid argument")
	ErrSnapshotNotFound       = lerr.New("snapshot not found")
	// ErrVolumeMustBeDetached: the change needs a migration, which vServer
	// only runs on a detached volume.
	ErrVolumeMustBeDetached = lerr.New("volume must be detached")
)

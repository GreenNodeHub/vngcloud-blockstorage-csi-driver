package cloud

import (
	lctx "context"

	lsdkVolumeV2 "github.com/vngcloud/vngcloud-go-sdk/v2/vngcloud/services/volume/v2"

	lsentity "github.com/vngcloud/vngcloud-blockstorage-csi-driver/pkg/cloud/entity"
	lserr "github.com/vngcloud/vngcloud-blockstorage-csi-driver/pkg/cloud/errors"
)

type Cloud interface {
	EitherCreateResizeVolume(pctx lctx.Context, preq lsdkVolumeV2.ICreateBlockVolumeRequest) (*lsentity.Volume, lserr.IError)
	GetVolumeByName(pvolName string) (*lsentity.Volume, lserr.IError)
	GetVolume(volumeID string) (*lsentity.Volume, lserr.IError)
	DeleteVolume(ctx lctx.Context, volID string) lserr.IError
	AttachVolume(ctx lctx.Context, instanceID, volumeID string) (*lsentity.Volume, lserr.IError)
	DetachVolume(ctx lctx.Context, instanceID, volumeID string) lserr.IError
	// IsDetachedFrom reads whether the volume is already off this instance,
	// without commanding anything. Used while a detach is paused by the
	// circuit-breaker, so recovery is still noticed promptly.
	IsDetachedFrom(pctx lctx.Context, pinstanceId, pvolumeId string) (bool, lserr.IError)
	ModifyVolumeType(ctx lctx.Context, pvolumeId, pvolumeType string, psize int) lserr.IError
	ResizeOrModifyDisk(ctx lctx.Context, volumeID string, newSizeBytes int64, options *ModifyDiskOptions) (newSize int64, err error)
	ExpandVolume(ctx lctx.Context, volumeID, volumeTypeID string, newSize uint64) error
	GetDeviceDiskID(pvolID string) (string, error)
	GetVolumeSnapshotByName(pctx lctx.Context, pvolID, psnapshotName string) (*lsentity.Snapshot, error)
	CreateSnapshotFromVolume(pctx lctx.Context, pclusterId, pvolId, psnapshotName string) (*lsentity.Snapshot, error)
	DeleteSnapshot(psnapshotID string) error
	ListSnapshots(pvolID string, ppage int, ppageSize int) (*lsentity.ListSnapshots, lserr.IError)
	GetVolumeTypeById(pvolTypeId string) (*lsentity.VolumeType, lserr.IError)
	GetDefaultVolumeType() (*lsentity.VolumeType, lserr.IError)
	GetVolumeTypeIdByName(zoneId string, volumeName string) (string, lserr.IError)
	GetListZones() (*lsentity.ListZones, lserr.IError)
}

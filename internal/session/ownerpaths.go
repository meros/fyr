package session

// The owner socket's paths. fyrd serves them (internal/front's OwnerHandler
// and its device operations, internal/peerwire's roster routes); fyr's auth,
// device, host, pair and root commands and the desktop apps call them.
const (
	OwnerPathSessionOnce    = "/session/once"
	OwnerPathSessionConfirm = "/session/confirm"

	OwnerPathDeviceAdd          = "/device/add"
	OwnerPathDeviceApprove      = "/device/approve"
	OwnerPathDeviceRevoke       = "/device/revoke"
	OwnerPathDeviceAllow        = "/device/allow"
	OwnerPathDeviceReadOnly     = "/device/readonly"
	OwnerPathDeviceUnlockSetup  = "/device/unlock-setup"
	OwnerPathDeviceUnlockRemove = "/device/unlock-remove"
	OwnerPathDeviceList         = "/device/list"

	OwnerPathAuthStatus = "/auth/status"
	OwnerPathAuthMode   = "/auth/mode"
	OwnerPathAuthOwner  = "/auth/owner"

	OwnerPathRootKeys = "/root/keys"

	OwnerPathHostBusy   = "/host/busy"
	OwnerPathHostList   = "/host/list"
	OwnerPathHostRemove = "/host/remove"
	OwnerPathHostRotate = "/host/rotate"
	OwnerPathHostDrive  = "/host/drive"
	OwnerPathPairInvite = "/pair/invite"
	OwnerPathPairJoin   = "/pair/join"

	OwnerPathPushNative       = "/push/native"
	OwnerPathPushNativeStream = "/push/native/stream"
	OwnerPathPushNativeAct    = "/push/native/act"

	OwnerPathQuickProjects = "/quick/projects"
	OwnerPathQuickThread   = "/quick/thread"
)

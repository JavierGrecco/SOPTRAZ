//go:build darwin

package diskinventory

type darwinAPFSStoreGraphSummary struct {
	NodeCount                              int
	MediaNodeCount                         int
	DriverCount                            int
	ProviderCount                          int
	ResolvedDriverCount                    int
	AppleRAIDSetCount                      int
	AppleLVMGroupCount                     int
	AppleLVMVolumeCount                    int
	RAIDRoster                             darwinRAIDRosterSummary
	GraphComplete                          bool
	RootMediaPropertiesValid               bool
	ProvidersResolved                      bool
	StorageProjectionComplete              bool
	ProjectedNodeCount                     int
	ProjectedEdgeCount                     int
	ATAIdentifyTargetCount                 int
	ATAIdentifyTargetDiscoveryComplete     bool
	ATAIdentifyTargets                     []darwinATAIdentifyTarget `json:"-"`
	ATAIdentityCaptureAttempted            bool
	ATAIdentityCaptureComplete             bool
	ATAIdentityReadSucceededCount          int
	ATAIdentityReadFailedCount             int
	ATAIdentityMalformedCount              int
	ATAIdentityWWNAvailableCount           int
	ATAIdentityObservations                []darwinATAIdentityObservation `json:"-"`
	NVMeIdentifyTargetCount                int
	NVMeIdentifyTargetDiscoveryComplete    bool
	NVMeIdentifyTargets                    []darwinNVMeIdentifyTarget `json:"-"`
	NVMeControllerIdentityCaptureAttempted bool
	NVMeControllerIdentityCaptureComplete  bool
	NVMeControllerReadSucceededCount       int
	NVMeControllerReadFailedCount          int
	NVMeControllerMalformedCount           int
	NVMeControllerIdentityAvailableCount   int
	NVMeControllerIdentityObservations     []darwinNVMeControllerIdentityObservation `json:"-"`
	Complete                               bool
}

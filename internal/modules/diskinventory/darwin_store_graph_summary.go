//go:build darwin

package diskinventory

type darwinAPFSStoreGraphSummary struct {
	NodeCount                int
	MediaNodeCount           int
	DriverCount              int
	ProviderCount            int
	ResolvedDriverCount      int
	GraphComplete            bool
	RootMediaPropertiesValid bool
	ProvidersResolved        bool
	Complete                 bool
}

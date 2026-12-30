package windowsstartup

const (
	StartupApprovalEnabled       = "enabled"
	StartupApprovalDisabled      = "disabled"
	StartupApprovalNotRecorded   = "not_recorded"
	StartupApprovalUnknown       = "unknown"
	StartupApprovalNotApplicable = "not_applicable"
)

type startupApprovalLookupKey struct {
	scope    string
	view     string
	category string
}

// Map only known startup-source categories to empirically observed registry
// locations. Other sources are deliberately not guessed.
func startupApprovalLookupForEntry(entry Entry) (startupApprovalLookupKey, bool) {
	if entry.Source == "" || entry.Source == "registry" {
		if entry.Kind != "run" {
			return startupApprovalLookupKey{}, false
		}
		switch entry.Scope {
		case "current_user":
			if entry.RegistryView == "shared" {
				return startupApprovalLookupKey{scope: "current_user", view: "shared", category: "Run"}, true
			}
		case "machine":
			switch entry.RegistryView {
			case "64_bit", "native":
				return startupApprovalLookupKey{scope: "machine", view: entry.RegistryView, category: "Run"}, true
			case "32_bit":
				return startupApprovalLookupKey{scope: "machine", view: "32_bit", category: "Run32"}, true
			}
		}
		return startupApprovalLookupKey{}, false
	}
	if entry.Source == "startup_folder" && (entry.Scope == "current_user" || entry.Scope == "machine") {
		return startupApprovalLookupKey{scope: entry.Scope, view: "not_applicable", category: "StartupFolder"}, true
	}
	return startupApprovalLookupKey{}, false
}

// StartupApproved's observed 12-byte layout is not a published Microsoft
// contract. The timestamp and remaining bytes are deliberately discarded.
func parseStartupApproval(kind string, data []byte) string {
	if len(data) != 12 || data[1] != 0 || data[2] != 0 || data[3] != 0 {
		return StartupApprovalUnknown
	}
	switch kind {
	case "run", "startup_shortcut", "startup_script", "startup_executable", "startup_file":
	default:
		return StartupApprovalUnknown
	}
	switch data[0] {
	case 0x02, 0x06:
		return StartupApprovalEnabled
	case 0x03, 0x07:
		return StartupApprovalDisabled
	default:
		return StartupApprovalUnknown
	}
}

func normalizeStartupApprovalState(value string) string {
	switch value {
	case StartupApprovalEnabled, StartupApprovalDisabled, StartupApprovalNotRecorded, StartupApprovalUnknown, StartupApprovalNotApplicable:
		return value
	default:
		return StartupApprovalUnknown
	}
}

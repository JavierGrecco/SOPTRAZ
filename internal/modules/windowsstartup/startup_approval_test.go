package windowsstartup

import "testing"

func TestParseStartupApprovalKnownStates(t *testing.T) {
	cases := []struct {
		name string
		kind string
		flag byte
		want string
	}{
		{name: "Run 0x02 enabled", kind: "run", flag: 0x02, want: StartupApprovalEnabled},
		{name: "Run 0x06 enabled", kind: "run", flag: 0x06, want: StartupApprovalEnabled},
		{name: "Run 0x03 disabled", kind: "run", flag: 0x03, want: StartupApprovalDisabled},
		{name: "Run 0x07 disabled", kind: "run", flag: 0x07, want: StartupApprovalDisabled},
		{name: "Startup folder 0x02 enabled", kind: "startup_shortcut", flag: 0x02, want: StartupApprovalEnabled},
		{name: "Startup folder 0x06 enabled", kind: "startup_shortcut", flag: 0x06, want: StartupApprovalEnabled},
		{name: "Startup folder 0x03 disabled", kind: "startup_shortcut", flag: 0x03, want: StartupApprovalDisabled},
		{name: "Startup folder 0x07 disabled", kind: "startup_shortcut", flag: 0x07, want: StartupApprovalDisabled},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := make([]byte, 12)
			data[0] = tc.flag
			if got := parseStartupApproval(tc.kind, data); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParseStartupApprovalRejectsUnknownOrMalformedValues(t *testing.T) {
	valid := make([]byte, 12)
	valid[0] = 0x02
	reserved := append([]byte(nil), valid...)
	reserved[2] = 1
	oversized := append(append([]byte(nil), valid...), 0)
	unknown := append([]byte(nil), valid...)
	unknown[0] = 0xff
	cases := []struct {
		name string
		kind string
		data []byte
	}{
		{name: "empty", kind: "run", data: nil},
		{name: "short", kind: "run", data: valid[:11]},
		{name: "oversized", kind: "run", data: oversized},
		{name: "reserved", kind: "run", data: reserved},
		{name: "unknown flag", kind: "run", data: unknown},
		{name: "RunOnce is outside this mapping", kind: "run_once", data: valid},
		{name: "unknown kind", kind: "service", data: valid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseStartupApproval(tc.kind, tc.data); got != StartupApprovalUnknown {
				t.Fatalf("got %q, want unknown", got)
			}
		})
	}
}

func TestStartupApprovalLookupForEntry(t *testing.T) {
	cases := []struct {
		name  string
		entry Entry
		want  startupApprovalLookupKey
		ok    bool
	}{
		{
			name:  "HKCU Run",
			entry: Entry{Kind: "run", Scope: "current_user", RegistryView: "shared"},
			want:  startupApprovalLookupKey{scope: "current_user", view: "shared", category: "Run"},
			ok:    true,
		},
		{
			name:  "HKLM 64-bit Run",
			entry: Entry{Kind: "run", Scope: "machine", RegistryView: "64_bit"},
			want:  startupApprovalLookupKey{scope: "machine", view: "64_bit", category: "Run"},
			ok:    true,
		},
		{
			name:  "HKLM 32-bit Run",
			entry: Entry{Kind: "run", Scope: "machine", RegistryView: "32_bit"},
			want:  startupApprovalLookupKey{scope: "machine", view: "32_bit", category: "Run32"},
			ok:    true,
		},
		{
			name:  "user Startup folder",
			entry: Entry{Source: "startup_folder", Kind: "startup_shortcut", Scope: "current_user", RegistryView: "not_applicable"},
			want:  startupApprovalLookupKey{scope: "current_user", view: "not_applicable", category: "StartupFolder"},
			ok:    true,
		},
		{
			name:  "machine Startup folder",
			entry: Entry{Source: "startup_folder", Kind: "startup_executable", Scope: "machine", RegistryView: "not_applicable"},
			want:  startupApprovalLookupKey{scope: "machine", view: "not_applicable", category: "StartupFolder"},
			ok:    true,
		},
		{
			name:  "RunOnce",
			entry: Entry{Kind: "run_once", Scope: "current_user", RegistryView: "shared"},
			ok:    false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := startupApprovalLookupForEntry(tc.entry)
			if ok != tc.ok || (ok && got != tc.want) {
				t.Fatalf("got %#v, %v; want %#v, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestNormalizeStartupApprovalStateFailsClosed(t *testing.T) {
	if got := normalizeStartupApprovalState("unexpected"); got != StartupApprovalUnknown {
		t.Fatalf("unexpected state normalized to %q", got)
	}
}

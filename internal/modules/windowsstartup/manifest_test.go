package windowsstartup

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

const uap5Namespace = "http://schemas.microsoft.com/appx/manifest/uap/windows10/5"
const desktopNamespace = "http://schemas.microsoft.com/appx/manifest/desktop/windows10"

func TestParseStartupTaskDeclarationsUWP(t *testing.T) {
	manifest := "<Package xmlns=\"http://schemas.microsoft.com/appx/manifest/foundation/windows10\" xmlns:uap5=\"" + uap5Namespace + "\"><Applications><Application Id=\"App\"><Extensions><uap5:Extension Category=\"windows.startupTask\"><uap5:StartupTask TaskId=\"LaunchOnLogin\" Enabled=\"false\" DisplayName=\"Demo App\" /></uap5:Extension></Extensions></Application></Applications></Package>"
	got, err := ParseStartupTaskDeclarations([]byte(manifest))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d declarations, want 1", len(got))
	}
	if got[0].TaskID != "LaunchOnLogin" || got[0].DisplayName != "Demo App" || got[0].Namespace != uap5Namespace {
		t.Fatalf("unexpected declaration: %#v", got[0])
	}
	if got[0].DeclaredEnabled == nil || *got[0].DeclaredEnabled {
		t.Fatalf("declared Enabled=false not preserved: %#v", got[0].DeclaredEnabled)
	}
}

func TestParseStartupTaskDeclarationsPackagedDesktop(t *testing.T) {
	manifest := "<Package xmlns=\"http://schemas.microsoft.com/appx/manifest/foundation/windows10\" xmlns:desktop=\"" + desktopNamespace + "\"><Applications><Application Id=\"App\"><Extensions><desktop:Extension Category=\"windows.startupTask\" Executable=\"App.exe\" EntryPoint=\"Windows.FullTrustApplication\"><desktop:StartupTask TaskId=\"DesktopStartup\" Enabled=\"1\" DisplayName=\"Desktop App\" /></desktop:Extension></Extensions></Application></Applications></Package>"
	got, err := ParseStartupTaskDeclarations([]byte(manifest))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].TaskID != "DesktopStartup" || got[0].DeclaredEnabled == nil || !*got[0].DeclaredEnabled {
		t.Fatalf("unexpected desktop declaration: %#v", got)
	}
	if got[0].Namespace != desktopNamespace {
		t.Fatalf("namespace = %q, want %q", got[0].Namespace, desktopNamespace)
	}
}

func TestParseStartupTaskDeclarationsRejectsForeignPackageNamespaces(t *testing.T) {
	manifest := "<Package xmlns=\"urn:untrusted:manifest\"><Applications><Application><Extensions>" +
		"<u:Extension xmlns:u=\"" + uap5Namespace + "\" Category=\"windows.startupTask\"><u:StartupTask TaskId=\"spoofed\" /></u:Extension>" +
		"</Extensions></Application></Applications></Package>"
	if _, err := ParseStartupTaskDeclarations([]byte(manifest)); !errors.Is(err, ErrStartupManifestInvalid) {
		t.Fatalf("foreign package namespace error = %v, want ErrStartupManifestInvalid", err)
	}
}

func TestParseStartupTaskDeclarationsIgnoresForeignAncestorNamespace(t *testing.T) {
	manifest := "<Package xmlns=\"http://schemas.microsoft.com/appx/manifest/foundation/windows10\">" +
		"<Applications xmlns=\"\"><Application><Extensions>" +
		"<u:Extension xmlns:u=\"" + uap5Namespace + "\" Category=\"windows.startupTask\"><u:StartupTask TaskId=\"spoofed\" /></u:Extension>" +
		"</Extensions></Application></Applications></Package>"
	declarations, err := ParseStartupTaskDeclarations([]byte(manifest))
	if err != nil {
		t.Fatalf("foreign subtree should be ignored, got %v", err)
	}
	if len(declarations) != 0 {
		t.Fatalf("foreign ancestor namespace yielded declarations: %#v", declarations)
	}
}

func TestParseStartupTaskDeclarationsTaskIDLengthContract(t *testing.T) {
	manifestFor := func(taskID string) []byte {
		return []byte("<Package xmlns=\"http://schemas.microsoft.com/appx/manifest/foundation/windows10\"><Applications><Application><Extensions>" +
			"<u:Extension xmlns:u=\"" + uap5Namespace + "\" Category=\"windows.startupTask\"><u:StartupTask TaskId=\"" + taskID + "\" /></u:Extension>" +
			"</Extensions></Application></Applications></Package>")
	}
	valid := strings.Repeat("a", 32767)
	declarations, err := ParseStartupTaskDeclarations(manifestFor(valid))
	if err != nil || len(declarations) != 1 {
		t.Fatalf("maximum schema TaskId should be accepted: declarations=%d err=%v", len(declarations), err)
	}
	if _, err := ParseStartupTaskDeclarations(manifestFor(valid + "a")); !errors.Is(err, ErrStartupManifestInvalid) {
		t.Fatalf("oversized TaskId error = %v, want ErrStartupManifestInvalid", err)
	}
}

func TestParseStartupTaskDeclarationsIgnoresOtherExtensions(t *testing.T) {
	manifest := "<Package xmlns=\"http://schemas.microsoft.com/appx/manifest/foundation/windows10\"><Applications><Application><Extensions>" +
		"<Extension Category=\"windows.backgroundTasks\"><StartupTask TaskId=\"No\" /></Extension>" +
		"<Extension Category=\"windows.startupTask\"><StartupTask TaskId=\"WrongNamespace\" /></Extension>" +
		"</Extensions></Application></Applications></Package>"
	got, err := ParseStartupTaskDeclarations([]byte(manifest))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("got declarations from unsupported namespace/category: %#v", got)
	}
}

func TestParseStartupTaskDeclarationsRejectsMalformedAndUnboundedInput(t *testing.T) {
	cases := []struct {
		name     string
		manifest []byte
		want     error
	}{
		{name: "empty", manifest: nil, want: ErrStartupManifestInvalid},
		{name: "wrong root", manifest: []byte("<NotPackage />"), want: ErrStartupManifestInvalid},
		{name: "malformed XML", manifest: []byte("<Package xmlns=\"http://schemas.microsoft.com/appx/manifest/foundation/windows10\"><Applications></Package>"), want: ErrStartupManifestInvalid},
		{name: "trailing text", manifest: []byte("<Package xmlns=\"http://schemas.microsoft.com/appx/manifest/foundation/windows10\" /> stray"), want: ErrStartupManifestInvalid},
		{name: "DTD", manifest: []byte("<!DOCTYPE Package [<!ENTITY x \"y\">]><Package />"), want: ErrStartupManifestDTD},
		{name: "missing TaskId", manifest: []byte("<Package xmlns=\"http://schemas.microsoft.com/appx/manifest/foundation/windows10\"><Applications><Application><Extensions><u:Extension xmlns:u=\"" + uap5Namespace + "\" Category=\"windows.startupTask\"><u:StartupTask /></u:Extension></Extensions></Application></Applications></Package>"), want: ErrStartupManifestInvalid},
		{name: "bad Enabled", manifest: []byte("<Package xmlns=\"http://schemas.microsoft.com/appx/manifest/foundation/windows10\"><Applications><Application><Extensions><u:Extension xmlns:u=\"" + uap5Namespace + "\" Category=\"windows.startupTask\"><u:StartupTask TaskId=\"x\" Enabled=\"yes\" /></u:Extension></Extensions></Application></Applications></Package>"), want: ErrStartupManifestInvalid},
		{name: "empty DisplayName", manifest: []byte("<Package xmlns=\"http://schemas.microsoft.com/appx/manifest/foundation/windows10\"><Applications><Application><Extensions><u:Extension xmlns:u=\"" + uap5Namespace + "\" Category=\"windows.startupTask\"><u:StartupTask TaskId=\"x\" DisplayName=\"\" /></u:Extension></Extensions></Application></Applications></Package>"), want: ErrStartupManifestInvalid},
		{name: "oversize", manifest: []byte(strings.Repeat("x", MaxStartupManifestBytes+1)), want: ErrStartupManifestTooLarge},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			_, err := ParseStartupTaskDeclarations(test.manifest)
			if !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
		})
	}
}

func TestParseStartupTaskDeclarationsLimitsDepthAndCount(t *testing.T) {
	deep := "<Package xmlns=\"http://schemas.microsoft.com/appx/manifest/foundation/windows10\">" + strings.Repeat("<x>", MaxStartupManifestDepth) +
		strings.Repeat("</x>", MaxStartupManifestDepth) + "</Package>"
	if _, err := ParseStartupTaskDeclarations([]byte(deep)); !errors.Is(err, ErrStartupManifestTooDeep) {
		t.Fatalf("deep manifest error = %v, want ErrStartupManifestTooDeep", err)
	}

	var builder strings.Builder
	builder.WriteString("<Package xmlns=\"http://schemas.microsoft.com/appx/manifest/foundation/windows10\"><Applications><Application><Extensions>")
	for index := 0; index <= MaxStartupManifestDeclarations; index++ {
		builder.WriteString(fmt.Sprintf("<u:Extension xmlns:u=\"%s\" Category=\"windows.startupTask\"><u:StartupTask TaskId=\"task-%d\" /></u:Extension>", uap5Namespace, index))
	}
	builder.WriteString("</Extensions></Application></Applications></Package>")
	if _, err := ParseStartupTaskDeclarations([]byte(builder.String())); !errors.Is(err, ErrStartupManifestTooMany) {
		t.Fatalf("declaration limit error = %v, want ErrStartupManifestTooMany", err)
	}
}

func FuzzParseStartupTaskDeclarations(f *testing.F) {
	validUWP := `<Package xmlns="http://schemas.microsoft.com/appx/manifest/foundation/windows10" xmlns:uap5="` + uap5Namespace + `"><Applications><Application Id="App"><Extensions><uap5:Extension Category="windows.startupTask"><uap5:StartupTask TaskId="LaunchOnLogin" Enabled="false" DisplayName="Demo App" /></uap5:Extension></Extensions></Application></Applications></Package>`
	validDesktop := `<Package xmlns="http://schemas.microsoft.com/appx/manifest/foundation/windows10" xmlns:desktop="` + desktopNamespace + `"><Applications><Application Id="App"><Extensions><desktop:Extension Category="windows.startupTask"><desktop:StartupTask TaskId="DesktopStartup" Enabled="1" /></desktop:Extension></Extensions></Application></Applications></Package>`
	foreignAncestor := `<Package xmlns="http://schemas.microsoft.com/appx/manifest/foundation/windows10"><Applications xmlns=""><Application><Extensions><u:Extension xmlns:u="` + uap5Namespace + `" Category="windows.startupTask"><u:StartupTask TaskId="spoofed" /></u:Extension></Extensions></Application></Applications></Package>`

	f.Add([]byte(validUWP))
	f.Add([]byte(validDesktop))
	f.Add([]byte(foreignAncestor))
	f.Add([]byte(`<!DOCTYPE Package [<!ENTITY x "y">]><Package />`))
	f.Add([]byte(`<Package xmlns="http://schemas.microsoft.com/appx/manifest/foundation/windows10"><Applications></Package>`))
	f.Add([]byte{0xff, 0xfe, 0x00, 0x80})

	f.Fuzz(func(t *testing.T, manifest []byte) {
		declarations, err := ParseStartupTaskDeclarations(manifest)
		if err != nil {
			return
		}
		if len(declarations) > MaxStartupManifestDeclarations {
			t.Fatalf("parser returned %d declarations, limit is %d", len(declarations), MaxStartupManifestDeclarations)
		}
		for index, declaration := range declarations {
			if !isSupportedStartupNamespace(declaration.Namespace) {
				t.Fatalf("declaration %d returned unsupported namespace %q", index, declaration.Namespace)
			}
			if err := validateManifestAttribute(declaration.TaskID, 32767, true); err != nil {
				t.Fatalf("declaration %d returned invalid TaskId: %v", index, err)
			}
			if declaration.DisplayName != "" {
				if err := validateManifestAttribute(declaration.DisplayName, 256, false); err != nil {
					t.Fatalf("declaration %d returned invalid DisplayName: %v", index, err)
				}
			}
		}
	})
}

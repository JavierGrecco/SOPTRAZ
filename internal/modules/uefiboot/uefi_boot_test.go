package uefiboot

import (
 "context"
 "encoding/binary"
 "testing"
)

type fakeSource struct{firmware string;vars map[string][]byte;fail map[string]error}
func(s fakeSource)FirmwareType(context.Context)(string,error){return s.firmware,nil}
func(s fakeSource)ReadVariable(_ context.Context,n string)([]byte,error){if e:=s.fail[n];e!=nil{return nil,e};v,ok:=s.vars[n];if !ok{return nil,ErrVariableNotFound};return append([]byte(nil),v...),nil}

func TestParseBootOrderRejectsInvalidAndDuplicate(t *testing.T){
 cases:=map[string][]byte{"empty":{},"odd":{1,0,2},"duplicate":{1,0,1,0},"oversized":make([]byte,MaxBootOptions*2+2)}
 for name,data:=range cases{t.Run(name,func(t *testing.T){if _,e:=ParseBootOrder(data);e==nil{t.Fatal("invalid BootOrder accepted")}})}
}
func TestParseLoadOptionParsesWindowsPathAndHashesSignature(t *testing.T){
 o,e:=ParseLoadOption(2,makeLoadOption("Windows Boot Manager","\\EFI\\Microsoft\\Boot\\bootmgfw.efi",2));if e!=nil{t.Fatal(e)}
 if !o.Active||o.Number!="Boot0002"||o.LoaderFamily!="windows_boot_manager"{t.Fatalf("unexpected option %#v",o)}
 if len(o.DevicePath)!=2||o.DevicePath[0].Kind!="hard_drive"||o.DevicePath[1].Kind!="file_path"{t.Fatalf("bad path %#v",o.DevicePath)}
 p:=o.DevicePath[0];if p.PartitionNumber!=3||p.PartitionStartLBA!=2048||p.PartitionSizeLBA!=102400||p.PartitionSignatureType!="gpt"||len(p.PartitionSignatureSHA256)!=64{t.Fatalf("bad partition node %#v",p)}
}
func TestParseLoadOptionRecognizesLinuxAndFallbackCandidates(t *testing.T){
 cases:=map[string]string{"\\EFI\\ubuntu\\shimx64.efi":"linux_bootloader_candidate","\\EFI\\systemd\\systemd-bootx64.efi":"systemd_boot_candidate","\\EFI\\BOOT\\BOOTX64.EFI":"uefi_fallback_candidate"}
 for path,want:=range cases{o,e:=ParseLoadOption(1,makeLoadOption("Entry",path,1));if e!=nil{t.Fatal(e)};if o.LoaderFamily!=want{t.Fatalf("%s got %s want %s",path,o.LoaderFamily,want)}}
}
func TestParseLoadOptionRejectsMalformedLengthUnsafePathAndSurrogate(t *testing.T){
 good:=makeLoadOption("Windows Boot Manager","\\EFI\\Microsoft\\Boot\\bootmgfw.efi",2)
 badLen:=append([]byte(nil),good...);binary.LittleEndian.PutUint16(badLen[4:6],0xffff)
 badPath:=makeLoadOption("Linux","\\EFI\\..\\evil.efi",1)
 badSurrogate:=append([]byte(nil),good...);badSurrogate[6],badSurrogate[7]=0,0xd8
 for name,data:=range map[string][]byte{"length":badLen,"path traversal":badPath,"surrogate":badSurrogate}{t.Run(name,func(t *testing.T){if _,e:=ParseLoadOption(1,data);e==nil{t.Fatal("invalid entry accepted")}})}
}
func TestCollectIsReadOnlyAndPartialWhenBootEntryIsMissing(t *testing.T){
 order:=make([]byte,4);binary.LittleEndian.PutUint16(order[:2],1);binary.LittleEndian.PutUint16(order[2:],2)
 s:=fakeSource{firmware:FirmwareUEFI,vars:map[string][]byte{"BootOrder":order,"BootCurrent":{1,0},"Boot0001":makeLoadOption("Windows Boot Manager","\\EFI\\Microsoft\\Boot\\bootmgfw.efi",2)}}
 r:=Collect(context.Background(),s)
 if r.Status!=StatusPartial||r.BootCurrent!="Boot0001"||len(r.Options)!=1||r.Findings[0].Code!="uefi_boot_option_missing"{t.Fatalf("unexpected report %#v",r)}
 if r.MutationsApplied||r.FirmwareWritesEnabled{t.Fatal("writes enabled")}
}
func TestCollectReportsBIOSAndDeniedAccess(t *testing.T){
 bios:=Collect(context.Background(),fakeSource{firmware:FirmwareBIOS});if bios.Status!=StatusUnsupported{t.Fatalf("BIOS status %s",bios.Status)}
 denied:=Collect(context.Background(),fakeSource{firmware:FirmwareUEFI,fail:map[string]error{"BootOrder":ErrVariableAccessDenied}})
 if denied.Status!=StatusPartial||len(denied.Findings)==0||denied.FirmwareWritesEnabled{t.Fatalf("unexpected denied report %#v",denied)}
}
func makeLoadOption(description,path string,sigType byte)[]byte{
 desc:=make([]byte,0,(len(description)+1)*2);for _,r:=range description{var b[2]byte;binary.LittleEndian.PutUint16(b[:],uint16(r));desc=append(desc,b[:]...)};desc=append(desc,0,0)
 file:=make([]byte,0,(len(path)+1)*2);for _,r:=range path{var b[2]byte;binary.LittleEndian.PutUint16(b[:],uint16(r));file=append(file,b[:]...)};file=append(file,0,0)
 h:=make([]byte,42);h[0],h[1]=4,1;binary.LittleEndian.PutUint16(h[2:4],42);binary.LittleEndian.PutUint32(h[4:8],3);binary.LittleEndian.PutUint64(h[8:16],2048);binary.LittleEndian.PutUint64(h[16:24],102400)
 for i:=0;i<16;i++{h[24+i]=byte(i+1)};mbr:=byte(2);if sigType==1{mbr=1};h[40],h[41]=mbr,sigType
 n:=make([]byte,4+len(file));n[0],n[1]=4,4;binary.LittleEndian.PutUint16(n[2:4],uint16(len(n)));copy(n[4:],file)
 dp:=append(append(append([]byte{},h...),n...),[]byte{0x7f,0xff,4,0}...)
 out:=make([]byte,6+len(desc)+len(dp));binary.LittleEndian.PutUint32(out[:4],1);binary.LittleEndian.PutUint16(out[4:6],uint16(len(dp)));copy(out[6:],desc);copy(out[6+len(desc):],dp);return out
}

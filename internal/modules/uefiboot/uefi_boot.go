package uefiboot

import (
 "context"
 "crypto/sha256"
 "encoding/binary"
 "encoding/hex"
 "errors"
 "fmt"
 "strings"
 "time"
 "unicode"
 "unicode/utf16"
)

const (
 SchemaVersion="1.0.0"
 StatusAvailable="available"
 StatusPartial="partial"
 StatusUnavailable="unavailable"
 StatusUnsupported="unsupported"
 FirmwareUEFI="uefi"
 FirmwareBIOS="bios"
 FirmwareUnknown="unknown"
 MaxBootOptions=256
 MaxVariableBytes=16<<10
 MaxDevicePathBytes=4<<10
 MaxDevicePathNodes=64
)

var (
 ErrUnsupported=errors.New("UEFI inventory unsupported")
 ErrVariableNotFound=errors.New("UEFI variable not found")
 ErrVariableAccessDenied=errors.New("UEFI variable access denied")
)

type Source interface {
 FirmwareType(context.Context)(string,error)
 ReadVariable(context.Context,string)([]byte,error)
}
type Finding struct { Code string \`json:"code"\`; Message string \`json:"message"\` }
type DevicePathNode struct {
 Instance int \`json:"instance"\`
 Kind string \`json:"kind"\`
 PartitionNumber uint32 \`json:"partition_number,omitempty"\`
 PartitionStartLBA uint64 \`json:"partition_start_lba,omitempty"\`
 PartitionSizeLBA uint64 \`json:"partition_size_lba,omitempty"\`
 PartitionSignatureType string \`json:"partition_signature_type,omitempty"\`
 PartitionSignatureSHA256 string \`json:"partition_signature_sha256,omitempty"\`
 Path string \`json:"path,omitempty"\`
}
type BootOption struct {
 Number string \`json:"number"\`
 OrderIndex int \`json:"order_index"\`
 Active bool \`json:"active"\`
 Description string \`json:"description"\`
 LoaderFamily string \`json:"loader_family"\`
 DevicePath []DevicePathNode \`json:"device_path"\`
 OptionalDataPresent bool \`json:"optional_data_present"\`
}
type Report struct {
 SchemaVersion string \`json:"schema_version"\`
 GeneratedAt time.Time \`json:"generated_at"\`
 Status string \`json:"status"\`
 FirmwareType string \`json:"firmware_type"\`
 BootCurrent string \`json:"boot_current,omitempty"\`
 BootNext string \`json:"boot_next,omitempty"\`
 BootOrder []string \`json:"boot_order"\`
 Options []BootOption \`json:"options"\`
 Findings []Finding \`json:"findings"\`
 MutationsApplied bool \`json:"mutations_applied"\`
 FirmwareWritesEnabled bool \`json:"firmware_writes_enabled"\`
 ScopeNote string \`json:"scope_note"\`
 PrivacyNotice string \`json:"privacy_notice"\`
}

func Collect(ctx context.Context,source Source) Report {
 r:=Report{SchemaVersion:SchemaVersion,GeneratedAt:time.Now().UTC().Round(0),Status:StatusUnavailable,FirmwareType:FirmwareUnknown,BootOrder:[]string{},Options:[]BootOption{},Findings:[]Finding{},MutationsApplied:false,FirmwareWritesEnabled:false,
 ScopeNote:"Consulta de solo lectura de BootCurrent, BootNext, BootOrder y Boot####. Windows puede requerir SE_SYSTEM_ENVIRONMENT_NAME; SOPTRAZ no eleva privilegios ni modifica el token. No cambia NVRAM, no ejecuta cargadores, no lee BCD, archivos EFI, GRUB ni sistemas de archivos, y no prueba que una entrada pueda arrancar. Las referencias del Device Path deben correlacionarse con GPT/MBR.",
 PrivacyNotice:"La etiqueta y ruta EFI se muestran como datos descriptivos del firmware. La firma GUID/MBR se pseudonimiza con SHA-256. No se leen números de serie, claves ni contenido de discos."}
 if ctx==nil {ctx=context.Background()}
 if source==nil {r.add("uefi_source_unavailable","No está disponible el proveedor UEFI.");return r}
 if err:=ctx.Err();err!=nil {r.Status=StatusPartial;r.add("uefi_collection_interrupted","La consulta se interrumpió antes de leer el firmware.");return r}
 firmware,err:=source.FirmwareType(ctx)
 if err!=nil {if errors.Is(err,ErrUnsupported){r.Status=StatusUnsupported;r.add("uefi_firmware_unsupported","La plataforma no permite consultar el firmware UEFI.")}else{r.add("uefi_firmware_type_unavailable","No se pudo determinar el modo de firmware.")};return r}
 switch firmware {case FirmwareUEFI:r.FirmwareType=FirmwareUEFI;case FirmwareBIOS:r.FirmwareType=FirmwareBIOS;r.Status=StatusUnsupported;r.add("uefi_legacy_bios","El equipo inició en modo BIOS heredado.");return r;default:r.add("uefi_firmware_type_unknown","El firmware no informó UEFI o BIOS reconocido.");return r}
 if v,e:=source.ReadVariable(ctx,"BootCurrent");e==nil {if n,pe:=parseSelection(v);pe==nil{r.BootCurrent=optionName(n)}else{r.add("uefi_boot_current_invalid","BootCurrent tiene formato inválido.")}}else if !errors.Is(e,ErrVariableNotFound){r.add("uefi_boot_current_unavailable","No se pudo consultar el arranque actual.")}
 if v,e:=source.ReadVariable(ctx,"BootNext");e==nil {if n,pe:=parseSelection(v);pe==nil{r.BootNext=optionName(n)}else{r.add("uefi_boot_next_invalid","BootNext tiene formato inválido.")}}else if !errors.Is(e,ErrVariableNotFound){r.add("uefi_boot_next_unavailable","No se pudo consultar el siguiente arranque.")}
 data,err:=source.ReadVariable(ctx,"BootOrder")
 if err!=nil {r.Status=StatusPartial;r.add("uefi_boot_order_unavailable","No se pudo leer BootOrder; el orden es desconocido.");return r}
 order,err:=ParseBootOrder(data)
 if err!=nil {r.Status=StatusPartial;r.add("uefi_boot_order_invalid","BootOrder está vacío, truncado, duplicado o supera el límite.");return r}
 for _,n:=range order {r.BootOrder=append(r.BootOrder,optionName(n))}
 for i,n:=range order {
  if ctx.Err()!=nil {r.add("uefi_option_enumeration_interrupted","La lectura se interrumpió; la captura es parcial.");break}
  name:=optionName(n);v,e:=source.ReadVariable(ctx,name)
  if e!=nil {if errors.Is(e,ErrVariableNotFound){r.add("uefi_boot_option_missing","BootOrder referencia una entrada Boot#### ausente.")}else{r.add("uefi_boot_option_read_failed","No se pudo leer una entrada Boot####.")};continue}
  o,e:=ParseLoadOption(n,v);if e!=nil{r.add("uefi_boot_option_invalid","Una entrada Boot#### contiene una estructura EFI_LOAD_OPTION inválida.");continue}
  o.OrderIndex=i;r.Options=append(r.Options,o)
 }
 if len(r.Findings)>0 {r.Status=StatusPartial}else{r.Status=StatusAvailable}
 return r
}
func(r *Report)add(code,message string){if r==nil||len(r.Findings)>=32{return};for _,f:=range r.Findings{if f.Code==code{return}};r.Findings=append(r.Findings,Finding{Code:code,Message:message})}
func ParseBootOrder(data []byte)([]uint16,error){
 if len(data)==0||len(data)%2!=0||len(data)>MaxBootOptions*2{return nil,errors.New("invalid BootOrder size")}
 out:=make([]uint16,len(data)/2);seen:=map[uint16]bool{}
 for i:=range out{n:=binary.LittleEndian.Uint16(data[i*2:i*2+2]);if seen[n]{return nil,errors.New("duplicate BootOrder item")};seen[n]=true;out[i]=n}
 return out,nil
}
func parseSelection(data []byte)(uint16,error){if len(data)!=2{return 0,errors.New("invalid Boot selection")};return binary.LittleEndian.Uint16(data),nil}
func ParseLoadOption(number uint16,data []byte)(BootOption,error){
 o:=BootOption{Number:optionName(number),LoaderFamily:"unknown",DevicePath:[]DevicePathNode{}}
 if len(data)<6||len(data)>MaxVariableBytes{return o,errors.New("EFI_LOAD_OPTION size outside range")}
 attrs:=binary.LittleEndian.Uint32(data[:4]);pathLen:=int(binary.LittleEndian.Uint16(data[4:6]))
 desc,used,err:=decodeUTF16(data[6:],128);if err!=nil{return o,err};start:=6+used
 if pathLen<4||pathLen>MaxDevicePathBytes||pathLen>len(data)-start{return o,errors.New("EFI device path length outside range")}
 nodes,paths,err:=parseDevicePath(data[start:start+pathLen]);if err!=nil{return o,err}
 o.Active=attrs&1!=0;o.Description=desc;o.DevicePath=nodes;o.OptionalDataPresent=start+pathLen<len(data)
 for _,p:=range paths{if f:=classifyLoader(p);f!="unknown"{o.LoaderFamily=f;break}}
 return o,nil
}
func parseDevicePath(data []byte)([]DevicePathNode,[]string,error){
 if len(data)<4||len(data)>MaxDevicePathBytes{return nil,nil,errors.New("device path size outside range")}
 nodes:=make([]DevicePathNode,0,8);paths:=map[int][]string{};offset,instance:=0,0;ended:=false
 for count:=0;offset<len(data)&&count<MaxDevicePathNodes;count++{
  if len(data)-offset<4{return nil,nil,errors.New("truncated device path header")}
  typ,sub:=data[offset],data[offset+1];size:=int(binary.LittleEndian.Uint16(data[offset+2:offset+4]))
  if size<4||size>len(data)-offset{return nil,nil,errors.New("invalid device path node size")}
  n:=data[offset:offset+size]
  switch{
  case typ==4&&sub==1:
   if size!=42{return nil,nil,errors.New("invalid hard-drive node")}
   node:=DevicePathNode{Instance:instance,Kind:"hard_drive",PartitionNumber:binary.LittleEndian.Uint32(n[4:8]),PartitionStartLBA:binary.LittleEndian.Uint64(n[8:16]),PartitionSizeLBA:binary.LittleEndian.Uint64(n[16:24])}
   mbr,sigType:=n[40],n[41];var sig []byte
   switch sigType{case 0:case 1:if mbr!=1{return nil,nil,errors.New("inconsistent MBR signature type")};node.PartitionSignatureType="mbr";sig=n[24:28]
   case 2:if mbr!=2{return nil,nil,errors.New("inconsistent GPT signature type")};node.PartitionSignatureType="gpt";sig=n[24:40]
   default:return nil,nil,errors.New("unsupported hard-drive signature type")}
   if len(sig)>0{sum:=sha256.Sum256(sig);node.PartitionSignatureSHA256=hex.EncodeToString(sum[:])};nodes=append(nodes,node)
  case typ==4&&sub==4:
   if size<6||(size-4)%2!=0{return nil,nil,errors.New("invalid file path node size")}
   p,used,e:=decodeUTF16(n[4:],512);if e!=nil||used!=size-4{return nil,nil,errors.New("invalid EFI file path")}
   p,e=normalizePath(p);if e!=nil{return nil,nil,e};nodes=append(nodes,DevicePathNode{Instance:instance,Kind:"file_path",Path:p});paths[instance]=append(paths[instance],p)
  case typ==0x7f&&sub==1:
   if size!=4{return nil,nil,errors.New("invalid end-instance node")};nodes=append(nodes,DevicePathNode{Instance:instance,Kind:"end_instance"});instance++
  case typ==0x7f&&sub==0xff:
   if size!=4||offset+size!=len(data){return nil,nil,errors.New("invalid end-entire node")};ended=true
  default:nodes=append(nodes,DevicePathNode{Instance:instance,Kind:"other"})
  }
  offset+=size;if ended{break}
 }
 if !ended||offset!=len(data){return nil,nil,errors.New("missing end-entire node or device path node limit reached")}
 joined:=make([]string,0,len(paths));for i:=0;i<=instance;i++{if p:=paths[i];len(p)>0{joined=append(joined,strings.Join(p,""))}}
 return nodes,joined,nil
}
func decodeUTF16(data []byte,max int)(string,int,error){
 if len(data)<2||max<1{return "",0,errors.New("invalid UTF-16 buffer")}
 units:=make([]uint16,0,min(len(data)/2,max));used:=0;terminated:=false
 for i:=0;i+1<len(data)&&len(units)<=max;i+=2{u:=binary.LittleEndian.Uint16(data[i:i+2]);used=i+2;if u==0{terminated=true;break};units=append(units,u)}
 if !terminated||len(units)>max{return "",0,errors.New("unterminated or oversized UTF-16 string")}
 for i,u:=range units{if u>=0xd800&&u<=0xdbff{if i+1>=len(units)||units[i+1]<0xdc00||units[i+1]>0xdfff{return "",0,errors.New("unpaired high surrogate")}}else if u>=0xdc00&&u<=0xdfff{if i==0||units[i-1]<0xd800||units[i-1]>0xdbff{return "",0,errors.New("unpaired low surrogate")}}}
 value:=string(utf16.Decode(units));for _,r:=range value{if unicode.IsControl(r)||unicode.Is(unicode.Cf,r){return "",0,errors.New("control character in firmware string")}}
 return value,used,nil
}
func normalizePath(v string)(string,error){
 v=strings.ReplaceAll(v,"/","\\");if v==""||len(v)>1024||strings.ContainsAny(v,":\x00"){return "",errors.New("EFI path rejected")}
 parts:=strings.Split(strings.Trim(v,"\\"),"\\");if len(parts)==0||len(parts)>64{return "",errors.New("EFI path component count outside range")}
 for _,p:=range parts{if p==""||p=="."||p==".."||len(p)>255{return "",errors.New("unsafe EFI path component")}}
 return "\\"+strings.Join(parts,"\\"),nil
}
func classifyLoader(v string)string{
 p:=strings.ToLower(strings.ReplaceAll(v,"/","\\"))
 switch{case strings.HasSuffix(p,"\\efi\\microsoft\\boot\\bootmgfw.efi"):return "windows_boot_manager"
 case strings.HasSuffix(p,"\\systemd-bootx64.efi"),strings.HasSuffix(p,"\\systemd-bootaa64.efi"):return "systemd_boot_candidate"
 case strings.HasSuffix(p,"\\shimx64.efi"),strings.HasSuffix(p,"\\shimaa64.efi"),strings.HasSuffix(p,"\\grubx64.efi"),strings.HasSuffix(p,"\\grubaa64.efi"),strings.HasSuffix(p,"\\grub.efi"):return "linux_bootloader_candidate"
 case strings.HasSuffix(p,"\\bootx64.efi"),strings.HasSuffix(p,"\\bootaa64.efi"):return "uefi_fallback_candidate"
 default:return "unknown"}
}
func optionName(n uint16)string{return fmt.Sprintf("Boot%04X",n)}
type unavailableSource struct{}
func(unavailableSource)FirmwareType(context.Context)(string,error){return FirmwareUnknown,ErrUnsupported}
func(unavailableSource)ReadVariable(context.Context,string)([]byte,error){return nil,ErrUnsupported}

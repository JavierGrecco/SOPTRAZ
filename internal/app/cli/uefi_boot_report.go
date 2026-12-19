package cli

import (
 "context"
 "fmt"
 "io"
 "time"

 "github.com/JavierGrecco/SOPTRAZ/internal/modules/uefiboot"
)

func runUEFIBootReport(args []string,stdout,stderr io.Writer)int{
 jsonOutput:=false
 for i:=1;i<len(args);i++{switch args[i]{case "--json":if jsonOutput{fmt.Fprintln(stderr,"opción repetida: --json");return 2};jsonOutput=true
 case "--help","-h":fmt.Fprintln(stdout,"uso: soptraz uefi-boot-report [--json]");return 0
 default:fmt.Fprintf(stderr,"opción no reconocida: %s\n",args[i]);return 2}}
 ctx,cancel:=context.WithTimeout(context.Background(),12*time.Second);defer cancel()
 r:=uefiboot.Collect(ctx,uefiboot.NewNativeSource())
 if jsonOutput{if c:=writeJSON(stdout,r);c!=0{return c}}else{writeUEFIBootText(stdout,r)}
 if r.Status==uefiboot.StatusUnavailable||r.Status==uefiboot.StatusUnsupported{return 1};return 0
}
func writeUEFIBootText(w io.Writer,r uefiboot.Report){
 fmt.Fprintln(w,"SOPTRAZ FIELD RESCUE — INVENTARIO DE ARRANQUE UEFI")
 fmt.Fprintf(w,"Estado: %s | firmware: %s | orden: %d | entradas legibles: %d\n",r.Status,r.FirmwareType,len(r.BootOrder),len(r.Options))
 show:=func(v string)string{if v==""{return "desconocido / no disponible"};return v}
 fmt.Fprintf(w,"BootCurrent: %s | BootNext: %s\n",show(r.BootCurrent),show(r.BootNext))
 for i,n:=range r.BootOrder{fmt.Fprintf(w,"  %02d. %s\n",i+1,n)}
 for _,o:=range r.Options{active:="inactiva";if o.Active{active="activa"};fmt.Fprintf(w,"%s | %s | %s | %s\n",o.Number,active,o.LoaderFamily,o.Description)
  for _,n:=range o.DevicePath{switch n.Kind{case "hard_drive":fmt.Fprintf(w,"  Partición declarada %d | LBA %d + %d | firma %s (%s)\n",n.PartitionNumber,n.PartitionStartLBA,n.PartitionSizeLBA,show(n.PartitionSignatureSHA256),show(n.PartitionSignatureType));case "file_path":fmt.Fprintf(w,"  Ruta EFI: %s\n",n.Path)}}
  if o.OptionalDataPresent{fmt.Fprintln(w,"  Datos opcionales presentes; contenido no leído.")}}
 for _,f:=range r.Findings{fmt.Fprintf(w,"Advertencia: %s\n",f.Message)}
 fmt.Fprintln(w,r.ScopeNote);fmt.Fprintln(w,r.PrivacyNotice);fmt.Fprintf(w,"Cambios NVRAM: %t | escrituras de firmware habilitadas: %t\n",r.MutationsApplied,r.FirmwareWritesEnabled)
}

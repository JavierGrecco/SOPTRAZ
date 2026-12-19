//go:build windows

package uefiboot

import (
 "context"
 "errors"
 "fmt"
 "runtime"
 "syscall"
 "unsafe"
)

const (
 globalVariableGUID="{8BE4DF61-93CA-11D2-AA0D-00E098032B8C}"
 firmwareBIOS=1
 firmwareUEFI=2
 errorEnvironmentVariableNotFound=syscall.Errno(203)
 errorAccessDenied=syscall.Errno(5)
 errorPrivilegeNotHeld=syscall.Errno(1314)
)
var (
 kernel32=syscall.NewLazyDLL("kernel32.dll")
 getFirmwareType=kernel32.NewProc("GetFirmwareType")
 getFirmwareEnvironmentVariableEx=kernel32.NewProc("GetFirmwareEnvironmentVariableExW")
)
type nativeSource struct{}
func NewNativeSource()Source{return nativeSource{}}
func(nativeSource)FirmwareType(ctx context.Context)(string,error){
 if ctx==nil{ctx=context.Background()};if err:=ctx.Err();err!=nil{return FirmwareUnknown,err}
 if err:=getFirmwareType.Find();err!=nil{return FirmwareUnknown,ErrUnsupported}
 var value uint32;result,_,callErr:=getFirmwareType.Call(uintptr(unsafe.Pointer(&value)));runtime.KeepAlive(&value)
 if result==0{if callErr!=nil{return FirmwareUnknown,fmt.Errorf("GetFirmwareType failed: %w",callErr)};return FirmwareUnknown,errors.New("GetFirmwareType returned no type")}
 switch value{case firmwareUEFI:return FirmwareUEFI,nil;case firmwareBIOS:return FirmwareBIOS,nil;default:return FirmwareUnknown,nil}
}
func(nativeSource)ReadVariable(ctx context.Context,name string)([]byte,error){
 if ctx==nil{ctx=context.Background()};if err:=ctx.Err();err!=nil{return nil,err}
 if !validVariableName(name){return nil,errors.New("UEFI variable name rejected")}
 if err:=getFirmwareEnvironmentVariableEx.Find();err!=nil{return nil,ErrUnsupported}
 namePtr,err:=syscall.UTF16PtrFromString(name);if err!=nil{return nil,err}
 guidPtr,err:=syscall.UTF16PtrFromString(globalVariableGUID);if err!=nil{return nil,err}
 buffer:=make([]byte,MaxVariableBytes);var attributes uint32
 read,_,callErr:=getFirmwareEnvironmentVariableEx.Call(uintptr(unsafe.Pointer(namePtr)),uintptr(unsafe.Pointer(guidPtr)),uintptr(unsafe.Pointer(&buffer[0])),uintptr(len(buffer)),uintptr(unsafe.Pointer(&attributes)))
 runtime.KeepAlive(namePtr);runtime.KeepAlive(guidPtr);runtime.KeepAlive(buffer);runtime.KeepAlive(&attributes)
 if read==0{if code,ok:=callErr.(syscall.Errno);ok{switch code{case 0:return nil,errors.New("UEFI API returned an empty result");case errorEnvironmentVariableNotFound:return nil,ErrVariableNotFound;case errorAccessDenied,errorPrivilegeNotHeld:return nil,ErrVariableAccessDenied}}
 if callErr!=nil{return nil,fmt.Errorf("UEFI variable read failed: %w",callErr)};return nil,errors.New("UEFI variable read failed")}
 if read>uintptr(len(buffer)){return nil,errors.New("UEFI variable result exceeds fixed buffer")}
 return append([]byte(nil),buffer[:int(read)]...),nil
}
func validVariableName(name string)bool{
 switch name{case "BootOrder","BootCurrent","BootNext":return true}
 if len(name)!=8||name[:4]!="Boot"{return false}
 for _,c:=range name[4:]{if(c<'0'||c>'9')&&(c<'A'||c>'F'){return false}}
 return true
}

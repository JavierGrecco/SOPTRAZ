//go:build windows

package uefiboot

import (
 "context"
 "testing"
 "time"
)

func TestNativeUEFIBootSmokeRemainsReadOnly(t *testing.T){
 ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second);defer cancel()
 r:=Collect(ctx,NewNativeSource())
 switch r.Status{case StatusAvailable,StatusPartial,StatusUnavailable,StatusUnsupported:default:t.Fatalf("unexpected status %q",r.Status)}
 if r.MutationsApplied||r.FirmwareWritesEnabled{t.Fatal("firmware writes must remain disabled")}
 if len(r.BootOrder)>MaxBootOptions||len(r.Options)>MaxBootOptions{t.Fatal("inventory exceeded bounds")}
}
func TestFirmwareVariableNameAllowlist(t *testing.T){
 for _,n:=range []string{"BootOrder","BootCurrent","BootNext","Boot0000","Boot00AF","BootFFFF"}{if !validVariableName(n){t.Fatalf("rejected %s",n)}}
 for _,n:=range []string{"Boot000g","Boot000","Boot12345","BootOrderExtra","SecureBoot","PK"}{if validVariableName(n){t.Fatalf("accepted %s",n)}}
}

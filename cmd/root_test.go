package cmd

import (
	"testing"

	"github.com/mythicalltd/featherwings/networkmanager"
)

func TestShouldReserveAutoTLSHTTPChallenge(t *testing.T) {
 tests:=[]struct{name string;autoTLS,fastDLEnabled bool;fastDLPort int;want bool}{
  {name:"FastDL owns port 80",autoTLS:true,fastDLEnabled:true,fastDLPort:80,want:false},
  {name:"FastDL uses another port",autoTLS:true,fastDLEnabled:true,fastDLPort:8080,want:true},
  {name:"FastDL disabled",autoTLS:true,want:true},
  {name:"auto TLS disabled",fastDLEnabled:true,fastDLPort:80,want:false},
 }
 for _,tt:=range tests{t.Run(tt.name,func(t *testing.T){if got:=shouldReserveAutoTLSHTTPChallenge(tt.autoTLS,tt.fastDLEnabled,tt.fastDLPort);got!=tt.want{t.Fatalf("got %v, want %v",got,tt.want)}})}
}


func TestAppendDualStackReservationProtectsBothFamilies(t *testing.T) {
	got:=appendDualStackReservation(nil,networkmanager.Reservation{Name:"wings-api",Address:"::",Port:8080,Protocol:networkmanager.ProtocolTCP})
	if len(got)!=2{t.Fatalf("expected IPv6 and IPv4 reservations, got %+v",got)}
	if got[0].Address!="::"||got[1].Address!="0.0.0.0"||got[1].Name!="wings-api-ipv4"{t.Fatalf("unexpected dual-stack reservations: %+v",got)}
}

func TestAppendDualStackReservationNormalizesEmptyWildcard(t *testing.T) {
	got:=appendDualStackReservation(nil,networkmanager.Reservation{Name:"wings-api",Address:"",Port:8080,Protocol:networkmanager.ProtocolTCP})
	if len(got)!=2||got[0].Address!="::"||got[1].Address!="0.0.0.0"{t.Fatalf("empty wildcard must protect both families, got %+v",got)}
}

func TestAppendDualStackReservationLeavesIPv4SpecificListenerAlone(t *testing.T) {
	got:=appendDualStackReservation(nil,networkmanager.Reservation{Name:"wings-api",Address:"0.0.0.0",Port:8080,Protocol:networkmanager.ProtocolTCP})
	if len(got)!=1||got[0].Address!="0.0.0.0"{t.Fatalf("IPv4-only listener must not gain an IPv6 reservation, got %+v",got)}
}

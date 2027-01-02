package cmd

import "testing"

func TestShouldReserveAutoTLSHTTPChallenge(t *testing.T) {
 tests:=[]struct{name string;autoTLS,fastDLEnabled bool;fastDLPort int;want bool}{
  {name:"FastDL owns port 80",autoTLS:true,fastDLEnabled:true,fastDLPort:80,want:false},
  {name:"FastDL uses another port",autoTLS:true,fastDLEnabled:true,fastDLPort:8080,want:true},
  {name:"FastDL disabled",autoTLS:true,want:true},
  {name:"auto TLS disabled",fastDLEnabled:true,fastDLPort:80,want:false},
 }
 for _,tt:=range tests{t.Run(tt.name,func(t *testing.T){if got:=shouldReserveAutoTLSHTTPChallenge(tt.autoTLS,tt.fastDLEnabled,tt.fastDLPort);got!=tt.want{t.Fatalf("got %v, want %v",got,tt.want)}})}
}

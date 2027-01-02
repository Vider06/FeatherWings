package networkmanager

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"testing"
)

func TestManagedRouteValidationAllowsDefaultsOnlyInReservedTables(t *testing.T) {
	contract:=Contract{ManagedRoutes:[]ManagedRoute{{
		ID:"mesh",Destination:"10.80.0.0/16",Gateway:"10.80.0.1",
		Device:"wg0",Table:10080,Metric:10,
	}}}
	if err:=ValidateContract(contract);err!=nil{t.Fatalf("valid managed route rejected: %v",err)}
	contract.ManagedRoutes[0].Destination="0.0.0.0/0"
	if err:=ValidateContract(contract);err!=nil{t.Fatalf("default route in reserved table rejected: %v",err)}
	contract.ManagedRoutes[0].Table=254
	if err:=ValidateContract(contract);err==nil||!strings.Contains(err.Error(),"reserved range"){
		t.Fatalf("expected reserved table rejection, got %v",err)
	}
}


func TestIPv6ManagedRoutesRejectKernelNormalizedZeroMetric(t *testing.T) {
	base := ManagedRoute{ID:"v6-default", Destination:"::/0", Device:"wan0", Table:10080, Metric:0}
	if err := validateManagedRoute(base); err == nil || !strings.Contains(err.Error(), "metric must be positive") {
		t.Fatalf("expected IPv6 metric zero to be rejected, got %v", err)
	}
	base.ID = "v4-default"
	base.Destination = "0.0.0.0/0"
	if err := validateManagedRoute(base); err != nil { t.Fatalf("IPv4 metric zero should remain valid: %v", err) }
}

func TestIPRouteApplyRepairsMissingManagedRouteBaseline(t *testing.T) {
	if runtime.GOOS != "linux" { t.Skip("iproute2 driver mutation tests are Linux-only") }
	runner := newFakeIPCommandRunner()
	driver := NewIPRouteDriver(runner)
	previous := Contract{ManagedRoutes: []ManagedRoute{{ID:"rebooted-route",Destination:"10.80.0.0/16",Device:"lo",Table:10080,Metric:10}}}
	plan, err := driver.Plan(context.Background(), previous, previous)
	if err != nil { t.Fatal(err) }
	if len(plan.Changes) != 0 { t.Fatalf("expected a no-op plan: %#v", plan.Changes) }
	if err := driver.Preflight(context.Background(), plan); err != nil { t.Fatalf("missing route should be repairable: %v", err) }
	if _, err := driver.Apply(context.Background(), plan); err != nil { t.Fatalf("apply should restore the missing route: %v", err) }
	if err := driver.HealthCheck(context.Background(), previous); err != nil { t.Fatalf("restored route failed health check: %v", err) }
}

func TestValidateManagedKernelRouteRecordAcceptsNumericScopes(t *testing.T) {
	record:=ipRouteRecord{Dst:"10.80.0.0/16",Dev:"wg0",Table:json.RawMessage("10080"),Protocol:"241",Type:"unicast",Scope:json.RawMessage("253")}
	raw:=map[string]json.RawMessage{"dst":json.RawMessage(`"10.80.0.0/16"`),"dev":json.RawMessage(`"wg0"`),"table":json.RawMessage("10080"),"protocol":json.RawMessage(`"241"`),"type":json.RawMessage(`"unicast"`),"scope":json.RawMessage("253")}
	if err:=validateManagedKernelRouteRecord(record,raw);err!=nil{t.Fatalf("numeric link scope should be accepted: %v",err)}
	record.Gateway="10.80.0.1";record.Scope=json.RawMessage("0")
	raw["gateway"]=json.RawMessage(`"10.80.0.1"`);raw["scope"]=json.RawMessage("0")
	if err:=validateManagedKernelRouteRecord(record,raw);err!=nil{t.Fatalf("numeric global scope should be accepted: %v",err)}
}

func TestValidateManagedKernelRouteRecordAllowsLinkdownOnlyForFailoverPrimary(t *testing.T) {
	record:=ipRouteRecord{Dst:"10.80.0.0/16",Dev:"fwprimary0",Table:json.RawMessage("10080"),Protocol:"241"}
	raw:=map[string]json.RawMessage{"dst":json.RawMessage(`"10.80.0.0/16"`),"dev":json.RawMessage(`"fwprimary0"`),"table":json.RawMessage(`10080`),"protocol":json.RawMessage(`"241"`),"flags":json.RawMessage(`["linkdown"]`)}
	if err:=validateManagedKernelRouteRecord(record,raw,true);err!=nil{t.Fatalf("validated primary linkdown route should be accepted: %v",err)}
	if err:=validateManagedKernelRouteRecord(record,raw);err==nil{t.Fatal("unrelated linkdown route must remain a hard error")}
}

func TestFailoverPrimaryRouteIsAllowedMissingOnlyWhenBackupIsActive(t *testing.T) {
	if runtime.GOOS != "linux" { t.Skip("kernel interface lookup is Linux-only") }
	previous:=Contract{ManagedRoutes:[]ManagedRoute{{ID:"primary",Destination:"10.80.0.0/16",Device:"fw-missing-primary",Table:10080,Metric:10},{ID:"backup",Destination:"10.80.0.0/16",Device:"lo",Table:10080,Metric:100}},FailoverGroups:[]ManagedFailoverGroup{{ID:"failover",PrimaryRouteID:"primary",BackupRouteID:"backup",ActiveRouteID:"backup"}}}
	desired:=cloneContract(previous)
	primary:=failoverPrimaryRoutes(previous,desired)
	if len(primary)!=1||primary[0].ID!="primary"{t.Fatalf("expected primary failover route, got %#v",primary)}
	missing:=missingFailoverPrimaryRouteKeys(routeDriverState{},primary)
	if len(missing)==0{t.Fatal("missing primary interface should permit the inactive primary route to be absent")}
	withAvailablePrimary:=[]ManagedRoute{{ID:"primary",Destination:"10.80.0.0/16",Device:"lo",Table:10080,Metric:10}}
	if got:=missingFailoverPrimaryRouteKeys(routeDriverState{},withAvailablePrimary);len(got)!=0{t.Fatal("an existing interface with a missing route should be repaired rather than skipped")}
	if len(withoutFailoverPrimaryRoutes(routeStateFromContract(previous),missing).Routes)!=1{t.Fatal("inactive primary route should be omitted from kernel reconciliation")}
	desired.FailoverGroups[0].ActiveRouteID="primary"
	if got:=failoverPrimaryRoutes(previous,desired);len(got)!=0{t.Fatalf("primary-active route must not be optional: %#v",got)}
}

func TestRouteStateSubsetAllowsMissingManagedRoutesButRejectsDrift(t *testing.T) {
	expected:=routeStateFromContract(Contract{ManagedRoutes:[]ManagedRoute{{ID:"mesh",Destination:"10.80.0.0/16",Device:"lo",Table:10080,Metric:10}}})
	if !routeStateIsSubset(routeDriverState{},expected){t.Fatal("missing managed route should be repairable")}
	unexpected:=routeStateFromContract(Contract{ManagedRoutes:[]ManagedRoute{{ID:"other",Destination:"10.81.0.0/16",Device:"lo",Table:10080,Metric:10}}})
	if routeStateIsSubset(unexpected,expected){t.Fatal("unexpected route must not be adopted as the managed baseline")}
}

func TestManagedRuleWildcardSelectorsMatchExplicitZeroPrefixes(t *testing.T) {
	wildcard:=ManagedRule{Family:4,Priority:10080,Table:10080}
	explicit:=wildcard
	explicit.Source="0.0.0.0/0"
	explicit.Destination="0.0.0.0/0"
	if !sameManagedRuleConfig(wildcard,explicit){t.Fatal("IPv4 /0 selectors must match the effective wildcard selector")}
	wildcard6:=ManagedRule{Family:6,Priority:10080,Table:10080}
	explicit6:=wildcard6
	explicit6.Source="::/0"
	explicit6.Destination="::/0"
	if !sameManagedRuleConfig(wildcard6,explicit6){t.Fatal("IPv6 /0 selectors must match the effective wildcard selector")}
}

func TestManagedRuleInventoryAcceptsNullInversionMarker(t *testing.T) {
	record:=ipRuleRecord{Priority:json.RawMessage("10080"),Table:json.RawMessage("10080")}
	raw:=map[string]json.RawMessage{"priority":json.RawMessage("10080"),"table":json.RawMessage("10080"),"not":json.RawMessage("null")}
	if _,err:=managedRuleFromInventory(4,record,raw);err!=nil{t.Fatalf("iproute2's null not marker means no inversion: %v",err)}
	raw["not"]=json.RawMessage("true")
	if _,err:=managedRuleFromInventory(4,record,raw);err==nil{t.Fatal("true inversion marker must remain rejected")}
}

func TestManagedRuleValidationAndRemovalApproval(t *testing.T) {
	previous:=Contract{ManagedRules:[]ManagedRule{{
		ID:"mesh-source",Family:4,Priority:10080,Source:"10.80.0.0/16",Table:10080,
	}}}
	if err:=ValidateContract(previous);err!=nil{t.Fatal(err)}
	if err:=ValidateTransition(previous,Contract{},nil);err==nil||!strings.Contains(err.Error(),"rule:mesh-source"){
		t.Fatalf("expected explicit rule removal approval, got %v",err)
	}
	if err:=ValidateTransition(previous,Contract{},[]string{"rule:mesh-source"});err!=nil{
		t.Fatalf("approved rule removal rejected: %v",err)
	}
}

func TestIPRouteDriverPlanIsDeclarative(t *testing.T) {
	driver:=NewIPRouteDriver(nil)
	previous:=Contract{}
	desired:=Contract{ManagedRoutes:[]ManagedRoute{{
		ID:"mesh",Destination:"10.80.0.0/16",Device:"wg0",Table:10080,
	}}}
	plan,err:=driver.Plan(context.Background(),previous,desired)
	if err!=nil{t.Fatal(err)}
	if len(plan.Changes)!=1||plan.Changes[0].Resource!="route:mesh"||plan.Changes[0].Action!="add"{
		t.Fatalf("unexpected route plan: %#v",plan.Changes)
	}
	var payload routeDriverPlan
	if err:=json.Unmarshal(plan.Opaque,&payload);err!=nil{t.Fatal(err)}
	if len(payload.Previous.Routes)!=0||len(payload.Desired.Routes)!=1{
		t.Fatalf("unexpected route payload: %#v",payload)
	}
}

func TestManagedRouteRejectsUnsafeIdentifiersAndInterfaceNames(t *testing.T) {
	route:=ManagedRoute{ID:"mesh;reboot",Destination:"10.80.0.0/16",Device:"wg0",Table:10080}
	if err:=validateManagedRoute(route);err==nil{t.Fatal("expected invalid route ID rejection")}
	route.ID="mesh";route.Device="wg0;reboot"
	if err:=validateManagedRoute(route);err==nil{t.Fatal("expected invalid interface rejection")}
}

func TestManagedKernelRouteRejectsUnsupportedRouteAttributes(t *testing.T) {
	record:=ipRouteRecord{Dst:"10.80.0.0/16",Gateway:"10.80.0.1",Dev:"wg0",Type:"unicast",Scope:json.RawMessage(`"global"`)}
	allowed:=map[string]json.RawMessage{
		"dst":nil,"gateway":nil,"dev":nil,"table":nil,"protocol":nil,
		"scope":nil,"type":nil,"metric":nil,
	}
	if err:=validateManagedKernelRouteRecord(record,allowed);err!=nil{
		t.Fatalf("supported route rejected: %v",err)
	}
	if err:=validateManagedKernelRouteRecord(record,map[string]json.RawMessage{"dst":nil,"multipath":nil});err==nil{
		t.Fatal("expected multipath route rejection")
	}
	if err:=validateManagedKernelRuleRecord(map[string]json.RawMessage{"priority":nil,"table":nil,"uidrange":nil});err==nil{
		t.Fatal("expected unsupported policy selector rejection")
	}
}

func TestManagedRoutesAllowParallelPathsWithDifferentMetrics(t *testing.T) {
	contract:=Contract{ManagedRoutes:[]ManagedRoute{
		{ID:"primary",Destination:"0.0.0.0/0",Gateway:"192.0.2.1",Device:"eth0",Table:10080,Metric:100},
		{ID:"backup",Destination:"0.0.0.0/0",Gateway:"198.51.100.1",Device:"eth1",Table:10080,Metric:200},
	}}
	if err:=ValidateContract(contract);err!=nil{t.Fatalf("parallel routes with unique metrics rejected: %v",err)}
	contract.ManagedRoutes[1].Metric=100
	if err:=ValidateContract(contract);err==nil{t.Fatal("expected duplicate kernel route-key rejection")}
}

func TestManagedRouteKernelKeyIncludesMetric(t *testing.T) {
	first:=ManagedRoute{Destination:"0.0.0.0/0",Table:10080,Metric:100}
	second:=ManagedRoute{Destination:"0.0.0.0/0",Table:10080,Metric:200}
	if managedRouteKernelKey(first)==managedRouteKernelKey(second){
		t.Fatal("route metrics must distinguish kernel route keys")
	}
}

func TestUnmanagedPolicyRuleCannotReferenceReservedTable(t *testing.T) {
	managed,err:=validateManagedPolicyRuleScope(1000,10080)
	if err==nil||managed||!strings.Contains(err.Error(),"references reserved FeatherWings table"){
		t.Fatalf("expected unmanaged rule pointing at reserved table to be rejected, managed=%v err=%v",managed,err)
	}
	managed,err=validateManagedPolicyRuleScope(1000,254)
	if err!=nil||managed{t.Fatalf("ordinary unmanaged policy rule should be ignored, managed=%v err=%v",managed,err)}
	managed,err=validateManagedPolicyRuleScope(10080,10080)
	if err!=nil||!managed{t.Fatalf("reserved manager policy rule should be inspected, managed=%v err=%v",managed,err)}
}

func TestIPRouteDriverApplyHealthAndRollback(t *testing.T) {
	if runtime.GOOS!="linux"{t.Skip("iproute2 driver mutation tests are Linux-only")}
	runner:=newFakeIPCommandRunner()
	driver:=NewIPRouteDriver(runner)
	previous:=Contract{}
	desired:=Contract{ManagedRoutes:[]ManagedRoute{{
		ID:"loopback-test",Destination:"127.0.0.0/8",Device:"lo",Table:10080,Metric:10,
	}}}
	plan,err:=driver.Plan(context.Background(),previous,desired)
	if err!=nil{t.Fatal(err)}
	if err:=driver.Preflight(context.Background(),plan);err!=nil{t.Fatal(err)}
	token,err:=driver.Apply(context.Background(),plan)
	if err!=nil{t.Fatal(err)}
	if err:=driver.HealthCheck(context.Background(),desired);err!=nil{t.Fatal(err)}
	if len(runner.routes4)!=1{t.Fatalf("expected one installed route, got %#v",runner.routes4)}
	if err:=driver.Rollback(context.Background(),plan,token);err!=nil{t.Fatal(err)}
	if len(runner.routes4)!=0{t.Fatalf("route rollback left managed routes behind: %#v",runner.routes4)}
}

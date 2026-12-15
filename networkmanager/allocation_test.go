package networkmanager

import "testing"

func TestFindAllocationConflictsRespectsAddressAndProtocol(t *testing.T) {
	reservations := []Reservation{{Name:"api", Address:"0.0.0.0", Port:8080, Protocol:ProtocolTCP}, {Name:"dns", Address:"10.0.0.53", Port:53, Protocol:ProtocolUDP}}
	allocations := []AllocationBinding{{ServerID:"one", Address:"192.0.2.10", Port:8080, Protocol:ProtocolTCP}, {ServerID:"two", Address:"10.0.0.53", Port:53, Protocol:ProtocolTCP}, {ServerID:"three", Address:"10.0.0.53", Port:53, Protocol:ProtocolUDP}}
	conflicts := FindAllocationConflicts(reservations, allocations)
	if len(conflicts) != 2 { t.Fatalf("expected two conflicts, got %+v", conflicts) }
	if conflicts[0].ProtectedPort != "api" || conflicts[1].ProtectedPort != "dns" { t.Fatalf("unexpected conflict order: %+v", conflicts) }
}

func TestFindAllocationConflictsTreatsWildcardAsGlobal(t *testing.T) {
	conflicts := FindAllocationConflicts([]Reservation{{Name:"sftp", Address:"::", Port:2022, Protocol:ProtocolTCP}}, []AllocationBinding{{ServerID:"one", Address:"203.0.113.2", Port:2022, Protocol:ProtocolTCP}})
	if len(conflicts) != 1 { t.Fatalf("expected wildcard conflict, got %+v", conflicts) }
}

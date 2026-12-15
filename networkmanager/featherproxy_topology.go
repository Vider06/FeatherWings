package networkmanager

import (
	"bytes"
	"sort"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

const maxFeatherProxyTopologySize = 8 << 20

type featherProxyTopology struct {
	Revision uint64 `json:"revision"`
	Mesh struct { Subnet string `json:"subnet"` } `json:"mesh"`
	Peers []featherProxyPeer `json:"peers"`
	Networks []featherProxyNetwork `json:"networks"`
	Proxies []featherProxyProxy `json:"proxies"`
}
type featherProxyPeer struct {
	ID string `json:"id"`
	PublicKey string `json:"public_key"`
	MeshIP string `json:"mesh_ip"`
	Endpoint string `json:"endpoint,omitempty"`
	Relay bool `json:"relay,omitempty"`
	Via string `json:"via,omitempty"`
	Keepalive int `json:"keepalive,omitempty"`
}
type featherProxyNetwork struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Subnet string `json:"subnet"`
	Slices map[string]string `json:"slices"`
	Policy string `json:"policy"`
	Members []featherProxyMember `json:"members"`
	Rules []featherProxyRule `json:"rules,omitempty"`
}
type featherProxyRule struct {
	From string `json:"from"`
	To string `json:"to"`
	Protocol string `json:"protocol"`
	Ports string `json:"ports,omitempty"`
}
type featherProxyMember struct {
	ServerUUID string `json:"server_uuid"`
	NodeID string `json:"node_id"`
	IP string `json:"ip"`
	Alias string `json:"alias,omitempty"`
}
type featherProxyProxy struct {
	ID string `json:"id"`
	NodeID string `json:"node_id"`
	Protocol string `json:"protocol"`
	Listen string `json:"listen"`
	Target string `json:"target"`
	ProxyProtocol bool `json:"proxy_protocol,omitempty"`
}

// decodeFeatherProxyTopology validates the structure used by the existing Panel FeatherProxy topology builder.
func decodeFeatherProxyTopology(raw []byte) (featherProxyTopology, error) {
	if len(raw)==0 || len(raw)>maxFeatherProxyTopologySize { return featherProxyTopology{},fmt.Errorf("FeatherProxy topology must be between 1 byte and %d bytes",maxFeatherProxyTopologySize) }
	var topology featherProxyTopology
	if err:=json.Unmarshal(raw,&topology);err!=nil{return featherProxyTopology{},fmt.Errorf("decode FeatherProxy topology: %w",err)}
	meshPrefix,meshErr:=netip.ParsePrefix(topology.Mesh.Subnet);if meshErr!=nil{return featherProxyTopology{},fmt.Errorf("invalid FeatherProxy mesh subnet: %w",meshErr)}
	peerIDs:=make(map[string]struct{},len(topology.Peers))
	for _,peer:=range topology.Peers {
		if strings.TrimSpace(peer.ID)=="" || strings.TrimSpace(peer.PublicKey)=="" || strings.TrimSpace(peer.MeshIP)=="" { return featherProxyTopology{},fmt.Errorf("every FeatherProxy peer requires id, public_key, and mesh_ip") }
		if _,exists:=peerIDs[peer.ID];exists{return featherProxyTopology{},fmt.Errorf("duplicate FeatherProxy peer id %q",peer.ID)};peerIDs[peer.ID]=struct{}{}
		peerIP,err:=netip.ParseAddr(peer.MeshIP);if err!=nil{return featherProxyTopology{},fmt.Errorf("peer %q has an invalid mesh IP: %w",peer.ID,err)};if !meshPrefix.Contains(peerIP){return featherProxyTopology{},fmt.Errorf("peer %q mesh IP is outside the mesh subnet",peer.ID)}
		if peer.Endpoint!="" { if err:=validateHostPort(peer.Endpoint);err!=nil{return featherProxyTopology{},fmt.Errorf("peer %q endpoint: %w",peer.ID,err)} }
	}
	networkIDs:=make(map[string]struct{},len(topology.Networks))
	for _,network:=range topology.Networks {
		if strings.TrimSpace(network.ID)=="" {return featherProxyTopology{},fmt.Errorf("FeatherProxy network id is required")}
		if _,exists:=networkIDs[network.ID];exists{return featherProxyTopology{},fmt.Errorf("duplicate FeatherProxy network id %q",network.ID)};networkIDs[network.ID]=struct{}{}
		prefix,err:=netip.ParsePrefix(network.Subnet);if err!=nil{return featherProxyTopology{},fmt.Errorf("network %q subnet: %w",network.ID,err)}
		members:=make(map[string]struct{},len(network.Members))
		for _,member:=range network.Members {
			if member.ServerUUID=="" || member.NodeID=="" || member.IP=="" {return featherProxyTopology{},fmt.Errorf("network %q contains a member with incomplete identity",network.ID)}
			if _,exists:=members[member.ServerUUID];exists{return featherProxyTopology{},fmt.Errorf("network %q contains duplicate member %q",network.ID,member.ServerUUID)};members[member.ServerUUID]=struct{}{}
			ip,err:=netip.ParseAddr(member.IP);if err!=nil{return featherProxyTopology{},fmt.Errorf("network %q member %q IP: %w",network.ID,member.ServerUUID,err)}
			if !prefix.Contains(ip){return featherProxyTopology{},fmt.Errorf("network %q member %q IP is outside its subnet",network.ID,member.ServerUUID)}
		}
	}
	proxyIDs:=make(map[string]struct{},len(topology.Proxies))
	proxyListeners:=make([]featherProxyProxy,0,len(topology.Proxies))
	for _,proxy:=range topology.Proxies {
		if strings.TrimSpace(proxy.ID)=="" || strings.TrimSpace(proxy.NodeID)=="" {return featherProxyTopology{},fmt.Errorf("FeatherProxy proxy requires id and node_id")}
		if _,exists:=proxyIDs[proxy.ID];exists{return featherProxyTopology{},fmt.Errorf("duplicate FeatherProxy proxy id %q",proxy.ID)};proxyIDs[proxy.ID]=struct{}{}
		protocol:=strings.ToLower(proxy.Protocol);if protocol!="tcp" && protocol!="udp" {return featherProxyTopology{},fmt.Errorf("proxy %q protocol must be tcp or udp",proxy.ID)}
		if err:=validateHostPort(proxy.Listen);err!=nil{return featherProxyTopology{},fmt.Errorf("proxy %q listen endpoint: %w",proxy.ID,err)}
		if err:=validateHostPort(proxy.Target);err!=nil{return featherProxyTopology{},fmt.Errorf("proxy %q target endpoint: %w",proxy.ID,err)}
		for _,existing:=range proxyListeners{existingHost,existingPort,_:=net.SplitHostPort(existing.Listen);host,portText,_:=net.SplitHostPort(proxy.Listen);port,_:=strconv.Atoi(portText);existingPortNumber,_:=strconv.Atoi(existingPort);protocolType:=Protocol(strings.ToLower(proxy.Protocol));if portsOverlap(existingHost,existingPortNumber,Protocol(strings.ToLower(existing.Protocol)),host,port,protocolType){return featherProxyTopology{},fmt.Errorf("FeatherProxy proxies %q and %q have overlapping listeners",existing.ID,proxy.ID)}}
		proxyListeners=append(proxyListeners,proxy)
	}
		for i, left := range topology.Networks {
		leftPrefix, _ := netip.ParsePrefix(left.Subnet)
		for _, right := range topology.Networks[i+1:] {
			rightPrefix, _ := netip.ParsePrefix(right.Subnet)
			if leftPrefix.Contains(rightPrefix.Addr()) || rightPrefix.Contains(leftPrefix.Addr()) { return featherProxyTopology{}, fmt.Errorf("FeatherProxy networks %q and %q have overlapping subnets", left.ID, right.ID) }
		}
	}
	return topology,nil
}

func validateHostPort(value string)error{
	host,portText,err:=net.SplitHostPort(value);if err!=nil{return err}
	if strings.TrimSpace(host)==""{return fmt.Errorf("host is required")}
	port,err:=strconv.Atoi(portText);if err!=nil || port<1 || port>65535{return fmt.Errorf("port must be between 1 and 65535")}
	if _,err:=netip.ParseAddr(host);err!=nil {
		name:=strings.TrimSuffix(strings.ToLower(host),".")
		if name=="" || len(name)>253{return fmt.Errorf("invalid host %q",host)}
		for _,label:=range strings.Split(name,"."){
			if label=="" || len(label)>63 || label[0]=='-' || label[len(label)-1]=='-' {return fmt.Errorf("invalid host %q",host)}
			for _,ch:=range label{if (ch<'a'||ch>'z')&&(ch<'0'||ch>'9')&&ch!='-'{return fmt.Errorf("invalid host %q",host)}}
		}
	}
	return nil
}

// validateFeatherProxyTopologyTransition protects public peer and proxy identities while allowing internal routes to change.
func validateFeatherProxyTopologyTransition(previous,desired featherProxyTopology)error{
	if previous.Mesh.Subnet!="" && desired.Mesh.Subnet!=previous.Mesh.Subnet{return fmt.Errorf("FeatherProxy mesh subnet is immutable")}
	previousPeers:=make(map[string]featherProxyPeer,len(previous.Peers));for _,peer:=range previous.Peers{previousPeers[peer.ID]=peer}
	for _,peer:=range desired.Peers{if old,exists:=previousPeers[peer.ID];exists{if old.PublicKey!=peer.PublicKey || old.MeshIP!=peer.MeshIP || normalizeEndpoint(old.Endpoint)!=normalizeEndpoint(peer.Endpoint){return fmt.Errorf("public identity for FeatherProxy peer %q is immutable",peer.ID)}}}
	previousNetworks:=make(map[string]featherProxyNetwork,len(previous.Networks));for _,network:=range previous.Networks{previousNetworks[network.ID]=network}
	for _,network:=range desired.Networks{if old,exists:=previousNetworks[network.ID];exists{if old.Subnet!=network.Subnet{return fmt.Errorf("subnet for FeatherProxy network %q is immutable",network.ID)};oldMembers:=make(map[string]string,len(old.Members));for _,member:=range old.Members{oldMembers[member.ServerUUID]=member.IP};for _,member:=range network.Members{if ip,ok:=oldMembers[member.ServerUUID];ok&&ip!=member.IP{return fmt.Errorf("private IP for server %q in network %q is immutable",member.ServerUUID,network.ID)}}}}
	previousProxies:=make(map[string]featherProxyProxy,len(previous.Proxies));for _,proxy:=range previous.Proxies{previousProxies[proxy.ID]=proxy}
	for _,proxy:=range desired.Proxies{if old,exists:=previousProxies[proxy.ID];exists{if normalizeEndpoint(old.Listen)!=normalizeEndpoint(proxy.Listen)||strings.ToLower(old.Protocol)!=strings.ToLower(proxy.Protocol)||old.ProxyProtocol!=proxy.ProxyProtocol{return fmt.Errorf("public listener for FeatherProxy proxy %q is immutable",proxy.ID)}}}
	return nil
}

func normalizeEndpoint(value string)string{
	host,port,err:=net.SplitHostPort(value);if err!=nil{return strings.TrimSpace(value)}
	return normalizeAddress(host)+":"+port
}

func compactJSON(raw []byte)([]byte,error){var output bytes.Buffer;if err:=json.Compact(&output,raw);err!=nil{return nil,err};return output.Bytes(),nil}

func sameFeatherProxyTopology(left,right featherProxyTopology)bool{
	leftBytes,err:=marshalCanonicalTopology(left);if err!=nil{return false}
	rightBytes,err:=marshalCanonicalTopology(right);if err!=nil{return false}
	return bytes.Equal(leftBytes,rightBytes)
}

func marshalCanonicalTopology(topology featherProxyTopology)([]byte,error){
	copy:=topology
	copy.Peers=append([]featherProxyPeer(nil),topology.Peers...)
	sort.Slice(copy.Peers,func(i,j int)bool{return copy.Peers[i].ID<copy.Peers[j].ID})
	copy.Networks=append([]featherProxyNetwork(nil),topology.Networks...)
	sort.Slice(copy.Networks,func(i,j int)bool{return copy.Networks[i].ID<copy.Networks[j].ID})
	for i:=range copy.Networks{copy.Networks[i].Members=append([]featherProxyMember(nil),copy.Networks[i].Members...);sort.Slice(copy.Networks[i].Members,func(a,b int)bool{return copy.Networks[i].Members[a].ServerUUID<copy.Networks[i].Members[b].ServerUUID})}
	copy.Proxies=append([]featherProxyProxy(nil),topology.Proxies...)
	sort.Slice(copy.Proxies,func(i,j int)bool{return copy.Proxies[i].ID<copy.Proxies[j].ID})
	return json.Marshal(copy)
}

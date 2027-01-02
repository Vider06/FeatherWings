package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const selectorDescription = "Accepts the string \"all\" or \"*\", an array of UUIDs, or an object with type \"all\" or \"uuids\" (the latter requires a uuids array). Swagger 2 has no native union keyword; x-anyOf documents the accepted alternatives."

func main() {
	root := filepath.Join("docs", "swagger")
	jsonPath := filepath.Join(root, "swagger.json")
	yamlPath := filepath.Join(root, "swagger.yaml")
	goPath := filepath.Join(root, "docs.go")

	jsonBytes, err := os.ReadFile(jsonPath)
	if err != nil { fail(err) }
	var spec map[string]any
	if err := json.Unmarshal(jsonBytes, &spec); err != nil { fail(fmt.Errorf("decode swagger.json: %w", err)) }
	requestSchemas := mutateJSONSpec(spec)
	updatedJSON, err := json.MarshalIndent(spec, "", "    ")
	if err != nil { fail(err) }
	updatedJSON = append(updatedJSON, '\n')
	if err := os.WriteFile(jsonPath, updatedJSON, 0644); err != nil { fail(err) }

	yamlBytes, err := os.ReadFile(yamlPath)
	if err != nil { fail(err) }
	updatedYAML, yamlRequests, err := mutateYAMLSpec(string(yamlBytes))
	if err != nil { fail(err) }
	if err := os.WriteFile(yamlPath, []byte(updatedYAML), 0644); err != nil { fail(err) }

	docBytes, err := os.ReadFile(goPath)
	if err != nil { fail(err) }
	updatedDoc, err := mutateDocTemplate(string(docBytes), spec)
	if err != nil { fail(err) }
	if err := os.WriteFile(goPath, []byte(updatedDoc), 0644); err != nil { fail(err) }

	fmt.Printf("Swagger post-processing complete: %d closed request schemas (JSON), %d (YAML); server selector union documented in all three artifacts.\n", requestSchemas, yamlRequests)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

func mutateJSONSpec(spec map[string]any) int {
	definitions, ok := spec["definitions"].(map[string]any)
	if !ok { panic("swagger.json has no definitions object") }
	sortEnumPairs(definitions)
	count := 0
	for name, raw := range definitions {
		if !strings.HasSuffix(name, "Request") { continue }
		schema, ok := raw.(map[string]any)
		if !ok || schema["type"] != "object" { continue }
		if _, ok := schema["properties"].(map[string]any); !ok { continue }
		if _, exists := schema["additionalProperties"]; exists { continue }
		schema["additionalProperties"] = false
		count++
	}
	request, ok := definitions["router.PermissionsInvalidateRequest"].(map[string]any)
	if !ok { panic("router.PermissionsInvalidateRequest schema not found") }
	properties, ok := request["properties"].(map[string]any)
	if !ok { panic("PermissionsInvalidateRequest has no properties") }
	servers, ok := properties["servers"].(map[string]any)
	if !ok { panic("PermissionsInvalidateRequest.servers schema not found") }
	delete(servers, "type")
	servers["description"] = selectorDescription
	servers["x-anyOf"] = serverSelectorAlternatives()
	return count
}

func sortEnumPairs(definitions map[string]any) {
	for _, raw := range definitions {
		schema, ok := raw.(map[string]any)
		if !ok { continue }
		enums, enumOK := schema["enum"].([]any)
		names, nameOK := schema["x-enum-varnames"].([]any)
		if !enumOK || !nameOK || len(enums) != len(names) || len(enums) < 2 { continue }
		type enumPair struct { value, name any }
		pairs := make([]enumPair, len(enums))
		for i := range enums { pairs[i] = enumPair{value: enums[i], name: names[i]} }
		sort.SliceStable(pairs, func(i,j int) bool { return fmt.Sprint(pairs[i].value) < fmt.Sprint(pairs[j].value) })
		for i,pair := range pairs { enums[i], names[i] = pair.value, pair.name }
		schema["enum"], schema["x-enum-varnames"] = enums, names
	}
}

func serverSelectorAlternatives() []any {
	uuidArray := map[string]any{"type":"array", "items":map[string]any{"type":"string","format":"uuid"}}
	allObject := map[string]any{
		"type":"object",
		"properties":map[string]any{"type":map[string]any{"type":"string","enum":[]any{"all"}}},
		"required":[]any{"type"},
		"additionalProperties":false,
	}
	uuidObject := map[string]any{
		"type":"object",
		"properties":map[string]any{
			"type":map[string]any{"type":"string","enum":[]any{"uuids"}},
			"uuids":uuidArray,
		},
		"required":[]any{"type","uuids"},
		"additionalProperties":false,
	}
	return []any{
		map[string]any{"type":"string","enum":[]any{"all","*"}},
		uuidArray,
		allObject,
		uuidObject,
	}
}

func indentation(line string) int { return len(line)-len(strings.TrimLeft(line," ")) }

func mutateYAMLSpec(source string) (string,int,error) {
	lines:=strings.Split(source,"\n")
	count:=0
	for i:=0;i<len(lines);i++ {
		if indentation(lines[i])!=2 || !strings.HasSuffix(strings.TrimSpace(lines[i]),":") { continue }
		name:=strings.TrimSuffix(strings.TrimSpace(lines[i]),":")
		if !strings.HasSuffix(name,"Request") { continue }
		end:=i+1
		for end<len(lines) && !(indentation(lines[end])==2 && strings.HasSuffix(strings.TrimSpace(lines[end]),":")) { end++ }
		typeIndex,hasProperties,hasAdditional:=-1,false,false
		for j:=i+1;j<end;j++ {
			if indentation(lines[j])!=4 { continue }
			trimmed:=strings.TrimSpace(lines[j])
			if trimmed=="type: object" { typeIndex=j }
			if trimmed=="properties:" { hasProperties=true }
			if strings.HasPrefix(trimmed,"additionalProperties:") { hasAdditional=true }
		}
		if typeIndex>=0 && hasProperties && !hasAdditional {
			lines=append(lines[:typeIndex+1],append([]string{"    additionalProperties: false"},lines[typeIndex+1:]...)...)
			count++
			i++
		}
	}
	start:=-1
	for i,line:=range lines {
		if indentation(line)==2 && strings.TrimSpace(line)=="router.PermissionsInvalidateRequest:" { start=i;break }
	}
	if start<0{return "",0,fmt.Errorf("router.PermissionsInvalidateRequest schema not found in swagger.yaml")}
	end:=start+1
	for end<len(lines) && !(indentation(lines[end])==2 && strings.HasSuffix(strings.TrimSpace(lines[end]),":")) { end++ }
	serversStart:=-1
	for i:=start+1;i<end;i++ { if indentation(lines[i])==6 && strings.TrimSpace(lines[i])=="servers:" { serversStart=i;break } }
	if serversStart<0{return "",0,fmt.Errorf("PermissionsInvalidateRequest.servers schema not found in swagger.yaml")}
	serversEnd:=serversStart+1
	for serversEnd<end && indentation(lines[serversEnd])>6 { serversEnd++ }
	block:=[]string{
		"      servers:",
		"        description: '"+strings.ReplaceAll(selectorDescription,"'","''")+"'",
		"        x-anyOf:",
		"          - type: string",
		"            enum: [all, '*']",
		"          - type: array",
		"            items:",
		"              type: string",
		"              format: uuid",
		"          - type: object",
		"            properties:",
		"              type:",
		"                type: string",
		"                enum: [all]",
		"            required: [type]",
		"            additionalProperties: false",
		"          - type: object",
		"            properties:",
		"              type:",
		"                type: string",
		"                enum: [uuids]",
		"              uuids:",
		"                type: array",
		"                items:",
		"                  type: string",
		"                  format: uuid",
		"            required: [type, uuids]",
		"            additionalProperties: false",
	}
	lines=append(lines[:serversStart],append(block,lines[serversEnd:]...)...)
	lines=sortYAMLEnumPairs(lines)
	return strings.Join(lines,"\n"),count,nil
}

func sortYAMLEnumPairs(lines []string) []string {
	start:=-1
	for i,line:=range lines { if indentation(line)==2 && strings.TrimSpace(line)=="backup.AdapterType:" { start=i;break } }
	if start<0 { return lines }
	end:=start+1
	for end<len(lines) && !(indentation(lines[end])==2 && strings.HasSuffix(strings.TrimSpace(lines[end]),":")) { end++ }
	enumStart,namesStart:=-1,-1
	for i:=start+1;i<end;i++ {
		if indentation(lines[i])==4 && strings.TrimSpace(lines[i])=="enum:" { enumStart=i }
		if indentation(lines[i])==4 && strings.TrimSpace(lines[i])=="x-enum-varnames:" { namesStart=i }
	}
	if enumStart<0 || namesStart<0 { return lines }
	enums,enumEnd:=readYAMLList(lines,enumStart)
	names,namesEnd:=readYAMLList(lines,namesStart)
	if len(enums)<2 || len(enums)!=len(names) { return lines }
	type enumPair struct { value,name string }
	pairs:=make([]enumPair,len(enums))
	for i:=range enums { pairs[i]=enumPair{value:enums[i],name:names[i]} }
	sort.SliceStable(pairs,func(i,j int)bool{return pairs[i].value<pairs[j].value})
	for i,pair:=range pairs { enums[i],names[i]=pair.value,pair.name }
	lines=replaceYAMLList(lines,enumStart,enumEnd,enums)
	lines=replaceYAMLList(lines,namesStart,namesEnd,names)
	return lines
}

func readYAMLList(lines []string,marker int)([]string,int) {
	values:=make([]string,0)
	end:=marker+1
	for end<len(lines) && indentation(lines[end])==4 && strings.HasPrefix(strings.TrimSpace(lines[end]),"- ") {
		value:=strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[end]),"- "))
		values=append(values,strings.Trim(value,"\\\"'"))
		end++
	}
	return values,end
}

func replaceYAMLList(lines []string,marker,end int,values []string)[]string {
	block:=[]string{lines[marker]}
	for _,value:=range values { block=append(block,"    - "+value) }
	return append(lines[:marker],append(block,lines[end:]...)...)
}

func mutateDocTemplate(source string, spec map[string]any) (string,error) {
	docSpecBytes,err:=json.Marshal(spec)
	if err!=nil{return "",err}
	var docSpec map[string]any
	if err:=json.Unmarshal(docSpecBytes,&docSpec);err!=nil{return "",err}
	info,ok:=docSpec["info"].(map[string]any)
	if !ok{return "",fmt.Errorf("Swagger info object not found")}
	docSpec["schemes"]="__SWAG_SCHEMES__"
	info["description"]="__SWAG_DESCRIPTION__"
	info["title"]="__SWAG_TITLE__"
	info["version"]="__SWAG_VERSION__"
	docSpec["host"]="__SWAG_HOST__"
	docSpec["basePath"]="__SWAG_BASEPATH__"
	updated,err:=json.MarshalIndent(docSpec,"","    ")
	if err!=nil{return "",err}
	placeholders:=[]struct{sentinel,expression string}{
		{"__SWAG_SCHEMES__","{{ marshal .Schemes }}"},
		{"__SWAG_DESCRIPTION__","{{escape .Description}}"},
		{"__SWAG_TITLE__","{{.Title}}"},
		{"__SWAG_VERSION__","{{.Version}}"},
		{"__SWAG_HOST__","{{.Host}}"},
		{"__SWAG_BASEPATH__","{{.BasePath}}"},
	}
	for _,p:=range placeholders{
		replacement:=p.expression
		if p.sentinel=="__SWAG_SCHEMES__"{updated=[]byte(strings.ReplaceAll(string(updated),"\""+p.sentinel+"\"",replacement));continue}
		updated=[]byte(strings.ReplaceAll(string(updated),"\""+p.sentinel+"\"",replacement))
	}
	const marker="const docTemplate = "
	start:=strings.Index(source,marker)
	if start<0{return "",fmt.Errorf("docs.go docTemplate constant not found")}
	endRelative:=strings.Index(source[start:], "\n\n// SwaggerInfo")
	if endRelative<0{return "",fmt.Errorf("docs.go SwaggerInfo boundary not found")}
	end:=start+endRelative
	return source[:start]+marker+goRawString(string(updated))+source[end:],nil
}

func goRawString(value string) string {
	parts:=strings.Split(value,"`")
	var builder strings.Builder
	for index,part:=range parts {
		if index>0 { builder.WriteString(" + \"\\x60\" + ") }
		builder.WriteByte('`')
		builder.WriteString(part)
		builder.WriteByte('`')
	}
	return builder.String()
}

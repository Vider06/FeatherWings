package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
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
	var yamlSpec yaml.Node
	if err := yaml.Unmarshal(yamlBytes, &yamlSpec); err != nil { fail(fmt.Errorf("decode swagger.yaml: %w", err)) }
	yamlRequests, err := mutateYAMLSpec(&yamlSpec)
	if err != nil { fail(err) }
	updatedYAML, err := yaml.Marshal(&yamlSpec)
	if err != nil { fail(err) }
	if err := os.WriteFile(yamlPath, updatedYAML, 0644); err != nil { fail(err) }

	docBytes, err := os.ReadFile(goPath)
	if err != nil { fail(err) }
	updatedDoc, err := mutateDocTemplate(string(docBytes))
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

func mappingValue(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode { return nil }
	for i:=0; i+1<len(node.Content); i+=2 { if node.Content[i].Value == key { return node.Content[i+1] } }
	return nil
}

func setMappingValue(node *yaml.Node, key string, value *yaml.Node) {
	if node.Kind != yaml.MappingNode { return }
	for i:=0; i+1<len(node.Content); i+=2 {
		if node.Content[i].Value == key { node.Content[i+1] = value; return }
	}
	node.Content = append(node.Content, &yaml.Node{Kind:yaml.ScalarNode,Tag:"!!str",Value:key}, value)
}

func removeMappingValue(node *yaml.Node, key string) {
	if node == nil || node.Kind != yaml.MappingNode { return }
	for i:=0; i+1<len(node.Content); i+=2 {
		if node.Content[i].Value == key { node.Content = append(node.Content[:i], node.Content[i+2:]...); return }
	}
}

func parseYAMLNode(source string) *yaml.Node {
	var document yaml.Node
	if err:=yaml.Unmarshal([]byte(source),&document);err!=nil{panic(err)}
	return document.Content[0]
}

func mutateYAMLSpec(document *yaml.Node) (int,error) {
	if document.Kind != yaml.DocumentNode || len(document.Content)==0 { return 0,fmt.Errorf("swagger.yaml has no document root") }
	root:=document.Content[0]
	definitions:=mappingValue(root,"definitions")
	if definitions==nil{return 0,fmt.Errorf("swagger.yaml has no definitions")}
	count:=0
	for i:=0;i+1<len(definitions.Content);i+=2{
		name:=definitions.Content[i].Value
		schema:=definitions.Content[i+1]
		if !strings.HasSuffix(name,"Request")||mappingValue(schema,"type")==nil||mappingValue(schema,"type").Value!="object"||mappingValue(schema,"properties")==nil||mappingValue(schema,"additionalProperties")!=nil{continue}
		setMappingValue(schema,"additionalProperties",&yaml.Node{Kind:yaml.ScalarNode,Tag:"!!bool",Value:"false"})
		count++
	}
	request:=mappingValue(definitions,"router.PermissionsInvalidateRequest")
	if request==nil{return 0,fmt.Errorf("router.PermissionsInvalidateRequest schema not found")}
	properties:=mappingValue(request,"properties")
	servers:=mappingValue(properties,"servers")
	if servers==nil{return 0,fmt.Errorf("PermissionsInvalidateRequest.servers schema not found")}
	removeMappingValue(servers,"type")
	setMappingValue(servers,"description",&yaml.Node{Kind:yaml.ScalarNode,Tag:"!!str",Value:selectorDescription})
	extension:=parseYAMLNode(`x-anyOf:
  - type: string
    enum: ["all", "*"]
  - type: array
    items:
      type: string
      format: uuid
  - type: object
    properties:
      type:
        type: string
        enum: [all]
    required: [type]
    additionalProperties: false
  - type: object
    properties:
      type:
        type: string
        enum: [uuids]
      uuids:
        type: array
        items:
          type: string
          format: uuid
    required: [type, uuids]
    additionalProperties: false`)
	for i:=0;i+1<len(extension.Content);i+=2{setMappingValue(servers,extension.Content[i].Value,extension.Content[i+1])}
	return count,nil
}

func mutateDocTemplate(source string) (string,error) {
	const marker = "const docTemplate = `"
	start:=strings.Index(source,marker)
	if start<0{return "",fmt.Errorf("docs.go docTemplate constant not found")}
	contentStart:=start+len(marker)
	endRelative:=strings.Index(source[contentStart:],"\x60")
	if endRelative<0{return "",fmt.Errorf("docs.go docTemplate terminator not found")}
	contentEnd:=contentStart+endRelative
	template:=source[contentStart:contentEnd]
	placeholders:=[]struct{ expression,sentinel string }{
		{"{{ marshal .Schemes }}","__SWAG_SCHEMES__"},
		{"{{escape .Description}}","__SWAG_DESCRIPTION__"},
		{"{{.Title}}","__SWAG_TITLE__"},
		{"{{.Version}}","__SWAG_VERSION__"},
		{"{{.Host}}","__SWAG_HOST__"},
		{"{{.BasePath}}","__SWAG_BASEPATH__"},
	}
	for _,p:=range placeholders{
		replacement:=p.sentinel
		if p.sentinel=="__SWAG_SCHEMES__"{replacement="\""+p.sentinel+"\""}
		template=strings.ReplaceAll(template,p.expression,replacement)
	}
	var spec map[string]any
	if err:=json.Unmarshal([]byte(template),&spec);err!=nil{return "",fmt.Errorf("parse docs.go template for post-processing: %w",err)}
	mutateJSONSpec(spec)
	updated,err:=json.MarshalIndent(spec,"","    ")
	if err!=nil{return "",err}
	for _,p:=range placeholders{
		replacement:=p.expression
		if p.sentinel=="__SWAG_SCHEMES__"{replacement=p.expression}
		updated=bytes.ReplaceAll(updated,[]byte("\""+p.sentinel+"\""),[]byte(replacement))
	}
	quoted:=strconv.Quote(string(updated))
	return source[:contentStart]+quoted+source[contentEnd+1:],nil
}

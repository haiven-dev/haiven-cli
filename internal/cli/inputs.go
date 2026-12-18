package cli

// inputObject is the JSON Schema of a command that takes no flags.
// A nil property map becomes an empty object so capabilities never emits null.
func inputObject(props map[string]any) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties":           props,
	}
}

func inputSchema(props map[string]any, required ...string) map[string]any {
	schema := inputObject(props)
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func strProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func boolProp(desc string) map[string]any {
	return map[string]any{"type": "boolean", "description": desc}
}

func strList(desc string) map[string]any {
	return map[string]any{
		"type":        "array",
		"description": desc,
		"items":       map[string]any{"type": "string"},
	}
}

// positional marks a scalar or a repeatable positional argument in a command's input schema.
func positional(index int, prop map[string]any) map[string]any {
	prop["x-haiven-position"] = index
	return prop
}

func intProp(desc string) map[string]any {
	return map[string]any{"type": "integer", "description": desc}
}

// fillCommandEffects sets writes and inputs on commands that existed before
// the studio area. Studio commands set their own values and are left alone.
func fillCommandEffects() {
	effects := map[string]struct {
		writes bool
		inputs map[string]any
	}{
		"version":      {inputs: inputObject(nil)},
		"help":         {inputs: inputSchema(map[string]any{"command": positional(0, strList("command words, for example sdk starter list"))})},
		"capabilities": {inputs: inputObject(nil)},
		"schema":       {inputs: inputSchema(map[string]any{"name": positional(0, strProp("schema name"))}, "name")},
		"explain":      {inputs: inputSchema(map[string]any{"code": positional(0, strProp("outcome or diagnostic code"))}, "code")},
		"sdk fake-server": {writes: true, inputs: inputSchema(map[string]any{
			"addr":         strProp("listen address"),
			"token":        strList("VALUE:USER[:expired|:invalid]"),
			"route":        strList("message type the router answers"),
			"rate-limited": strList("message type the rate limiter rejects"),
			"deferred":     strList("message type answered only on /control/answer-deferred"),
			"record":       strProp("JSON Lines transcript path"),
			"ready-file":   strProp("file that receives the listening addresses"),
		})},
		"sdk demo open": {writes: true, inputs: inputSchema(map[string]any{
			"demo":         positional(0, strProp("unity-bossroom, unreal-lyra or godot-demo")),
			"sdk-root":     strProp("pinned demo or development SDK checkout"),
			"sdk-revision": strProp("full commit ID of the checkout"),
			"dest":         strProp("generated project folder"),
			"api-root":     strProp("source checkout for the local backend"),
			"backend":      strProp("local-api, wsfixture or auto"),
			"unity":        strProp("Unity Editor executable"),
			"oauth":        boolProp("use the local API's browser sign-in"),
			"engine":       strProp("Unreal Engine root or editor"),
			"content":      strProp("Lyra project created from Fab"),
			"item":         strList("item entitlement mapping code=item"),
			"godot":        strProp("Godot editor executable"),
			"no-editor":    boolProp("prepare the checkout without launching an editor"),
		}, "demo", "sdk-root", "sdk-revision")},
		"sdk demo build": {writes: true, inputs: inputSchema(map[string]any{
			"demo":         positional(0, strProp("unity-bossroom or unreal-lyra")),
			"sdk-root":     strProp("SDK checkout containing the demo"),
			"sdk-revision": strProp("full commit ID of the SDK checkout"),
			"target":       strProp("linux64, win64 or osx"),
			"dest":         strProp("generated demo folder"),
			"out":          strProp("standalone output folder"),
			"unity":        strProp("Unity editor executable"),
			"engine":       strProp("Unreal Engine root"),
			"content":      strProp("Lyra project whose content is copied in"),
			"item":         strList("item entitlement mapping code=item"),
			"editor-only":  boolProp("compile LyraEditor without packaging a client"),
			"timeout":      map[string]any{"type": "number", "description": "Unity build timeout in seconds"},
		}, "demo", "sdk-root", "sdk-revision", "target")},
		"sdk demo register": {writes: true, inputs: inputSchema(map[string]any{
			"demo":         positional(0, strProp("unity-bossroom")),
			"sdk-root":     strProp("SDK checkout containing the assembled demo"),
			"sdk-revision": strProp("full commit ID of the SDK checkout"),
			"dest":         strProp("assembled demo folder"),
			"hub-cli":      strProp("Unity CLI command or path"),
		}, "demo", "sdk-root", "sdk-revision")},
		"sdk starter list": {inputs: inputSchema(map[string]any{
			"engine":   strProp("engine catalog tag"),
			"journey":  strProp("onboarding journey"),
			"platform": strProp("supported host platform"),
			"feature":  strProp("required feature"),
		})},
		"sdk starter describe": {inputs: inputSchema(map[string]any{"starter": positional(0, strProp("starter id"))}, "starter")},
		"sdk starter create": {writes: true, inputs: inputSchema(map[string]any{
			"starter": positional(0, strProp("starter id")),
			"dest":    strProp("new project destination"),
			"preview": boolProp("plan without writing"),
			"yes":     boolProp("send the reviewed plan"),
			"param":   strList("recipe parameter name=value"),
		}, "starter", "dest")},
		"sdk starter integrate": {writes: true, inputs: inputSchema(map[string]any{
			"starter": positional(0, strProp("starter id")),
			"project": strProp("existing project root"),
			"preview": boolProp("plan without writing"),
			"yes":     boolProp("send the reviewed plan"),
			"param":   strList("recipe parameter name=value"),
		}, "starter", "project")},
		"sdk starter run": {writes: true, inputs: inputSchema(map[string]any{
			"starter": positional(0, strProp("starter id")),
			"project": strProp("project root"),
			"param":   strList("recipe parameter name=value"),
		}, "starter", "project")},
		"sdk starter verify": {inputs: inputSchema(map[string]any{
			"project": strProp("project root"),
			"starter": strProp("starter id for a project without a CLI lock"),
		}, "project")},
		"api list": {inputs: inputSchema(map[string]any{
			"openapi": strList("API description file or URL"),
			"surface": strList("surface name"),
			"match":   strProp("path text, case-insensitive"),
		})},
		"api call": {inputs: inputSchema(map[string]any{
			"method":       positional(0, strProp("HTTP method")),
			"path":         positional(1, strProp("request path")),
			"p":            strList("path parameter name=value"),
			"q":            strList("query parameter name=value"),
			"f":            strList("form field name=value"),
			"body":         strProp("JSON body, @file or @-"),
			"surface":      strProp("API surface"),
			"dry-run":      boolProp("print the request without sending it"),
			"show-secrets": boolProp("do not redact secret fields in the response"),
			"base-url":     strProp("API base URL"),
			"openapi":      strList("API description file or URL"),
		}, "method", "path")},
	}
	for _, c := range commands {
		spec, ok := effects[c.name]
		if !ok {
			if c.inputs == nil {
				c.inputs = inputObject(nil)
			}
			continue
		}
		c.writes = spec.writes
		c.destructive = false
		c.inputs = spec.inputs
	}
}

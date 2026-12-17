package plugincontract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v5"
)

// defValidator 按契约文档里的一个定义校验 JSON；首次使用时编译。
type defValidator struct {
	ref    string
	label  string
	once   sync.Once
	schema *jsonschema.Schema
	err    error
}

func (v *defValidator) validate(raw []byte) error {
	v.once.Do(func() {
		compiler := jsonschema.NewCompiler()
		if err := compiler.AddResource("plugin-v3.schema.json", bytes.NewReader(SchemaJSON)); err != nil {
			v.err = err
			return
		}
		v.schema, v.err = compiler.Compile("plugin-v3.schema.json" + v.ref)
	})
	if v.err != nil {
		return fmt.Errorf("compile %s schema: %w", v.label, v.err)
	}
	var document any
	if err := json.Unmarshal(raw, &document); err != nil {
		return fmt.Errorf("%s JSON: %w", v.label, err)
	}
	if err := v.schema.Validate(document); err != nil {
		return fmt.Errorf("%s schema: %w", v.label, err)
	}
	return nil
}

var (
	manifestValidator = &defValidator{label: "manifest"}
	uiValidator       = &defValidator{ref: "#/$defs/UI", label: "ui"}
	envelopeValidator = &defValidator{ref: "#/$defs/ActionEnvelope", label: "action envelope"}
)

// ValidateManifestJSON 按契约校验插件清单。
func ValidateManifestJSON(raw []byte) error { return manifestValidator.validate(raw) }

// ValidateUIJSON 按契约 UI 校验 ui.json。
func ValidateUIJSON(raw []byte) error { return uiValidator.validate(raw) }

// ValidateActionEnvelopeJSON 按契约 ActionEnvelope 校验动作进程输出的信封。
func ValidateActionEnvelopeJSON(raw []byte) error { return envelopeValidator.validate(raw) }

package configjson

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/ngicks/kama/kamaruntime/validator"
)

func TestParseAutomationProfile(t *testing.T) {
	warnings := captureWarnings(t)
	p, err := ParseAutomationProfile([]byte(
		`{"type":"ansible","units":[{"unit":"hostid/default","vars":{"hostid":"00bab10c"}},{"unit":"motd/default"}]}`,
	))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := p.Value().(AnsibleProfile)
	want := []AutomationUse{
		{Unit: "hostid/default", Vars: map[string]any{"hostid": "00bab10c"}},
		{Unit: "motd/default"},
	}
	if !ok || !reflect.DeepEqual(got.Units, want) {
		t.Errorf("Value() = %+v, want units %+v", p.Value(), want)
	}
	if warnings.Len() != 0 {
		t.Errorf("warnings = %s, want none", warnings)
	}
}

func TestParseAutomationUnit(t *testing.T) {
	warnings := captureWarnings(t)
	u, err := ParseAutomationUnit([]byte(
		`{"type":"ansible-role","vars":[{"name":"user","required":true},{"name":"password","required":true,"secret":true}]}`,
	))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := u.Value().(AnsibleRoleUnit)
	want := []VarDecl{{Name: "user", Required: true}, {Name: "password", Required: true, Secret: true}}
	if !ok || !reflect.DeepEqual(got.Vars, want) {
		t.Errorf("Value() = %+v, want vars %+v", u.Value(), want)
	}
	if warnings.Len() != 0 {
		t.Errorf("warnings = %s, want none", warnings)
	}
}

func TestParseAutomation_unknownTypeIsAnError(t *testing.T) {
	if _, err := ParseAutomationProfile([]byte(`{"type":"puppet"}`)); !errors.Is(err, validator.ErrOneOf) {
		t.Errorf("profile: err = %v, want validator.ErrOneOf", err)
	}
	if _, err := ParseAutomationUnit([]byte(`{"type":"ansible"}`)); !errors.Is(err, validator.ErrOneOf) {
		t.Errorf("unit: err = %v, want validator.ErrOneOf", err)
	}
}

func TestParseAutomationUnit_varNames(t *testing.T) {
	for body, want := range map[string]string{
		`{"type":"ansible-role","vars":[{"name":"a"},{"required":true}]}`: "vars[1].name is required",
		`{"type":"ansible-role","vars":[{"name":"a"},{"name":"a"}]}`:      `vars[1].name "a" is declared twice`,
	} {
		if _, err := ParseAutomationUnit([]byte(body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", body, err, want)
		}
	}
}

func TestParseAutomation_unknownMembersWarn(t *testing.T) {
	warnings := captureWarnings(t)
	if _, err := ParseAutomationProfile([]byte(`{"type":"ansible","hosts":"x","units":[{"unit":"a/v","when":"y"}]}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseAutomationUnit([]byte(`{"type":"ansible-role","tags":"x","vars":[{"name":"a","default":"y"}]}`)); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"hosts", "units[0].when", "tags", "vars[0].default"} {
		if !strings.Contains(warnings.String(), key) {
			t.Errorf("warnings = %s, want one naming %s", warnings, key)
		}
	}
}

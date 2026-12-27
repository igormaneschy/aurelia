package bridge

import (
	"reflect"
	"strings"
	"testing"
)

func TestWithSoftRulesCarriesFlagInRequestOptions(t *testing.T) {
	req := Request{Command: "query"}
	if !withSoftRules(req, true).Options.SoftRulesEnforced {
		t.Fatal("enforce flag not carried in request options")
	}
	if withSoftRules(req, false).Options.SoftRulesEnforced {
		t.Fatal("record stage must send the flag as false")
	}
}

func TestSoftRulesFlagIsNotASecurityContextField(t *testing.T) {
	t3 := reflect.TypeOf(SecurityContext{})
	for i := 0; i < t3.NumField(); i++ {
		if strings.Contains(strings.ToLower(t3.Field(i).Name), "soft") {
			t.Fatalf("SecurityContext gained field %s; that changes every approval fingerprint", t3.Field(i).Name)
		}
	}
}

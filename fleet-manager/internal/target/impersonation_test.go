package target

import (
	"reflect"
	"testing"

	"github.com/spf13/pflag"
	"k8s.io/client-go/rest"
)

func TestImpersonationForAConnectionWithoutAConfiguredUser(t *testing.T) {
	var options Options
	flags := pflag.NewFlagSet("target", pflag.ContinueOnError)
	options.AddFlags(flags)
	if err := flags.Parse([]string{"--as", "reader", "--as-uid", "reader-uid", "--as-group", "viewers", "--as-group", "auditors"}); err != nil {
		t.Fatal(err)
	}
	config := &rest.Config{}
	options.applyImpersonation(config)
	want := rest.ImpersonationConfig{UserName: "reader", UID: "reader-uid", Groups: []string{"viewers", "auditors"}}
	if !reflect.DeepEqual(config.Impersonate, want) {
		t.Errorf("impersonation for a connection without a configured user = %+v, want %+v", config.Impersonate, want)
	}
}

package acceptance

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore/arm"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	network "github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/servicenetworking/armservicenetworking"
	"github.com/gruntwork-io/terratest/modules/terraform"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/util/wait"
)

type ownership struct {
	byo         *arm.ResourceID
	nodes       string
	wafID       string
	controllers *network.TrafficControllerInterfaceClient
	policies    *network.SecurityPoliciesInterfaceClient
}

func azureOwnership(t *testing.T) ownership {
	t.Helper()
	opts := &terraform.Options{TerraformDir: variable(t, "GAIA_AKS_STACK")}
	byo, err := arm.ParseResourceID(terraform.OutputContext(t, t.Context(), opts, "byo_id"))
	require.NoError(t, err)
	cred, err := azidentity.NewAzureCLICredential(nil)
	require.NoError(t, err)
	controllers, err := network.NewTrafficControllerInterfaceClient(byo.SubscriptionID, cred, nil)
	require.NoError(t, err)
	policies, err := network.NewSecurityPoliciesInterfaceClient(byo.SubscriptionID, cred, nil)
	require.NoError(t, err)
	return ownership{
		byo:         byo,
		nodes:       variable(t, "GAIA_AKS_NODE_GROUP"),
		wafID:       terraform.OutputContext(t, t.Context(), opts, "gateway_waf_id"),
		controllers: controllers,
		policies:    policies,
	}
}

func (o ownership) managed(ctx context.Context) ([]string, error) {
	pager := o.controllers.NewListByResourceGroupPager(o.nodes, nil)
	var names []string
	for pager.More() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		for _, item := range page.Value {
			if item.Name != nil {
				names = append(names, *item.Name)
			}
		}
	}
	return names, nil
}

func (o ownership) wafAttached(ctx context.Context, group, name string) (bool, error) {
	pager := o.policies.NewListByTrafficControllerPager(group, name, nil)
	for pager.More() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return false, err
		}
		for _, item := range page.Value {
			p := item.Properties
			if p != nil && p.ProvisioningState != nil && string(*p.ProvisioningState) == "Succeeded" && p.WafPolicy != nil && p.WafPolicy.ID != nil && strings.EqualFold(*p.WafPolicy.ID, o.wafID) {
				return true, nil
			}
		}
	}
	return false, nil
}

func TestAzureGatewayOwnership(t *testing.T) {
	if os.Getenv("GAIA_AKS_LIVE") != "1" {
		t.Skip("requires the disposable Azure gateway stack")
	}
	o := azureOwnership(t)
	err := wait.PollUntilContextTimeout(t.Context(), 5*time.Second, 8*time.Minute, true, func(ctx context.Context) (bool, error) {
		names, err := o.managed(ctx)
		if err != nil || len(names) != 1 {
			return false, err
		}
		managed, err := o.wafAttached(ctx, o.nodes, names[0])
		if err != nil || !managed {
			return false, err
		}
		return o.wafAttached(ctx, o.byo.ResourceGroupName, o.byo.Name)
	})
	require.NoError(t, err, "both controller-owned and Terraform-owned gateways must bind the expected WAF policy")
}

// Run after deleting the Gateway API objects and before destroying the Terraform stack.
func TestAzureGatewayRetirement(t *testing.T) {
	if os.Getenv("GAIA_AKS_LIVE") != "1" || os.Getenv("GAIA_AKS_RETIREMENT") != "1" {
		t.Skip("requires the controller teardown phase")
	}
	azureOwnership(t).verifyRetired(t)
}

func (o ownership) verifyRetired(t *testing.T) {
	t.Helper()
	err := wait.PollUntilContextTimeout(t.Context(), 5*time.Second, 16*time.Minute, true, func(ctx context.Context) (bool, error) {
		names, err := o.managed(ctx)
		return len(names) == 0, err
	})
	require.NoError(t, err, "controller-owned Azure gateway must disappear before AKS destroy")
	b, err := o.controllers.Get(t.Context(), o.byo.ResourceGroupName, o.byo.Name, nil)
	require.NoError(t, err, "Terraform-owned gateway must survive Kubernetes teardown")
	require.NotNil(t, b.ID)
	require.True(t, strings.EqualFold(*b.ID, o.byo.String()))
}

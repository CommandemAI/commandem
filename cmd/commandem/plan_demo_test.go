package main

import (
	"context"
	"testing"
	"time"
)

func TestSeededDemoPlanDoesNotInvokeAccountOrMachineCollectors(t *testing.T) {
	usageCalls, resourceCalls := 0, 0
	original := planCollectors{
		usage: func(time.Time) (fleetUsageReport, error) {
			usageCalls++
			return fleetUsageReport{SchemaVersion: 1, Rows: []fleetUsageRow{{Provider: "private-account"}}}, nil
		},
		resources: func(context.Context) ([]planResourceCapacity, error) {
			resourceCalls++
			return []planResourceCapacity{{Name: "private-machine", Total: intPointer(16)}}, nil
		},
	}
	demo := seededDemoPlanCollectors(original, true)
	usage, usageErr := demo.usage(time.Now())
	resources, resourcesErr := demo.resources(context.Background())
	if usageCalls != 0 || resourceCalls != 0 {
		t.Fatalf("demo invoked real account or machine collector: %d/%d", usageCalls, resourceCalls)
	}
	if usage.Rows == nil || len(usage.Rows) != 0 || resources == nil || len(resources) != 0 {
		t.Fatalf("demo emitted host/account data or ambiguous nil arrays: %#v %#v", usage, resources)
	}
	if usageErr == nil || resourcesErr == nil || usageErr.Error() != demoPlanUnavailable || resourcesErr.Error() != demoPlanUnavailable {
		t.Fatalf("intentional omissions must remain source errors: %v %v", usageErr, resourcesErr)
	}
	ordinary := seededDemoPlanCollectors(original, false)
	gotUsage, gotUsageErr := ordinary.usage(time.Now())
	gotResources, gotResourcesErr := ordinary.resources(context.Background())
	if usageCalls != 1 || resourceCalls != 1 || gotUsageErr != nil || gotResourcesErr != nil ||
		len(gotUsage.Rows) != 1 || gotUsage.Rows[0].Provider != "private-account" ||
		len(gotResources) != 1 || gotResources[0].Name != "private-machine" {
		t.Fatal("ordinary Plan collector behavior changed")
	}
}

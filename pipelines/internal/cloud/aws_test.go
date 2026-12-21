package cloud

import (
	"context"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

type describeInstancesFunc func(*ec2.DescribeInstancesInput) (*ec2.DescribeInstancesOutput, error)

func (f describeInstancesFunc) DescribeInstances(
	_ context.Context, in *ec2.DescribeInstancesInput, _ ...func(*ec2.Options),
) (*ec2.DescribeInstancesOutput, error) {
	return f(in)
}

// The account's machines the platform made, by their Name tag, every page.
func TestAWSMachinesOfThePlatform(t *testing.T) {
	t.Parallel()

	launched := time.Date(2026, 12, 17, 21, 13, 0, 0, time.UTC)
	named := func(name, zone string) ec2types.Instance {
		return ec2types.Instance{
			LaunchTime: aws.Time(launched), Placement: &ec2types.Placement{AvailabilityZone: aws.String(zone)},
			Tags: []ec2types.Tag{{Key: aws.String("Name"), Value: aws.String(name)}},
		}
	}
	client := describeInstancesFunc(func(in *ec2.DescribeInstancesInput) (*ec2.DescribeInstancesOutput, error) {
		if in.NextToken == nil {
			return &ec2.DescribeInstancesOutput{NextToken: aws.String("page2"), Reservations: []ec2types.Reservation{
				{Instances: []ec2types.Instance{named("stroppy-acme-7902005f-db-1", "eu-west-1a"), named("other", "eu-west-1a")}},
			}}, nil
		}

		return &ec2.DescribeInstancesOutput{Reservations: []ec2types.Reservation{
			{Instances: []ec2types.Instance{named("stroppy-acme-7902005f-runner-1", "eu-west-1b")}},
		}}, nil
	})

	machines, err := readAWSMachines(context.Background(), client)
	require.NoError(t, err)
	require.Equal(t, []spec.CloudMachine{
		{Name: "stroppy-acme-7902005f-db-1", Zone: "eu-west-1a", CreatedAt: launched},
		{Name: "stroppy-acme-7902005f-runner-1", Zone: "eu-west-1b", CreatedAt: launched},
	}, machines)
}

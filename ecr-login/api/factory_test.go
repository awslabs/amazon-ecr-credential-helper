// Copyright Amazon.com, Inc. or its affiliates. All Rights Reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License"). You may
// not use this file except in compliance with the License. A copy of the
// License is located at
//
//	http://aws.amazon.com/apache2.0/
//
// or in the "license" file accompanying this file. This file is distributed
// on an "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either
// express or implied. See the License for the specific language governing
// permissions and limitations under the License.

package api

import (
	"context"
	"errors"
	"net/http"
	"os"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/stretchr/testify/assert"
)

func TestDefaultClientFactoryECREndpoint(t *testing.T) {
	factory := DefaultClientFactory{}

	testCases := []struct {
		name         string
		newClient    func(context.Context, string) (Client, error)
		region       string
		endpointURL  string
		expectedHost string
	}{
		{
			name:         "regional",
			newClient:    factory.NewClientFromRegion,
			region:       "us-west-2",
			expectedHost: "api.ecr.us-west-2.amazonaws.com",
		},
		{
			name:         "FIPS",
			newClient:    factory.NewClientWithFipsEndpoint,
			region:       "us-west-2",
			expectedHost: "api.ecr-fips.us-west-2.amazonaws.com",
		},
		{
			name:         "FIPS in GovCloud",
			newClient:    factory.NewClientWithFipsEndpoint,
			region:       "us-gov-west-1",
			expectedHost: "api.ecr-fips.us-gov-west-1.amazonaws.com",
		},
		{
			name:         "FIPS with a configured endpoint URL",
			newClient:    factory.NewClientWithFipsEndpoint,
			region:       "us-west-2",
			endpointURL:  "https://ecr.example.com",
			expectedHost: "ecr.example.com",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv("AWS_ACCESS_KEY_ID", "AKID")
			t.Setenv("AWS_SECRET_ACCESS_KEY", "example-secret-value")
			t.Setenv("AWS_CONFIG_FILE", os.DevNull)
			t.Setenv("AWS_SHARED_CREDENTIALS_FILE", os.DevNull)
			t.Setenv("AWS_PROFILE", "")
			t.Setenv("AWS_CA_BUNDLE", "")
			t.Setenv("AWS_DEFAULTS_MODE", "")
			t.Setenv("AWS_IGNORE_CONFIGURED_ENDPOINT_URLS", "false")
			t.Setenv("AWS_USE_FIPS_ENDPOINT", "")
			t.Setenv("AWS_USE_DUALSTACK_ENDPOINT", "")
			t.Setenv("AWS_ENDPOINT_URL", "")
			t.Setenv("AWS_ENDPOINT_URL_ECR", testCase.endpointURL)
			t.Setenv("AWS_ECR_DISABLE_CACHE", "true")

			client, err := testCase.newClient(context.Background(), testCase.region)
			if !assert.NoError(t, err) {
				return
			}

			var host string
			errRecorded := errors.New("request recorded")
			_, err = client.(*defaultClient).ecrClient.GetAuthorizationToken(
				context.Background(),
				&ecr.GetAuthorizationTokenInput{},
				func(o *ecr.Options) {
					o.Retryer = aws.NopRetryer{}
					o.HTTPClient = smithyhttp.ClientDoFunc(func(r *http.Request) (*http.Response, error) {
						host = r.URL.Host
						return nil, errRecorded
					})
				},
			)

			assert.ErrorIs(t, err, errRecorded)
			assert.Equal(t, testCase.expectedHost, host)
		})
	}
}

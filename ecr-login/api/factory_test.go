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
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials/ssocreds"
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
		useFIPS      string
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
			name:         "FIPS with AWS_USE_FIPS_ENDPOINT=false",
			newClient:    factory.NewClientWithFipsEndpoint,
			region:       "us-west-2",
			useFIPS:      "false",
			expectedHost: "api.ecr-fips.us-west-2.amazonaws.com",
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
			setAWSEnv(t)
			t.Setenv("AWS_ACCESS_KEY_ID", "AKID")
			t.Setenv("AWS_SECRET_ACCESS_KEY", "example-secret-value")
			t.Setenv("AWS_USE_FIPS_ENDPOINT", testCase.useFIPS)
			t.Setenv("AWS_ENDPOINT_URL_ECR", testCase.endpointURL)

			client, err := testCase.newClient(context.Background(), testCase.region)
			if !assert.NoError(t, err) {
				return
			}

			assert.Equal(t, testCase.expectedHost, ecrRequestHost(t, client))
		})
	}
}

// IAM Identity Center does not have a FIPS endpoint in every region, so its request has to go to the
// regional endpoint. The test answers that request in memory.
func TestNewClientWithFipsEndpointKeepsFIPSOutOfCredentialProvider(t *testing.T) {
	noError := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	const startURL = "https://example.awsapps.com/start"
	tokenPath, err := ssocreds.StandardCachedTokenFilepath(startURL)
	noError(err)
	noError(os.MkdirAll(filepath.Dir(tokenPath), 0700))
	token := fmt.Sprintf(`{"accessToken":"token","expiresAt":%q}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	noError(os.WriteFile(tokenPath, []byte(token), 0600))

	configPath := filepath.Join(home, "config")
	noError(os.WriteFile(configPath, []byte(`[default]
sso_start_url = `+startURL+`
sso_region = us-west-2
sso_account_id = 123456789012
sso_role_name = example
`), 0600))

	setAWSEnv(t)
	t.Setenv("AWS_CONFIG_FILE", configPath)

	var ssoRequests []string
	savedLoadOption := userAgentLoadOption
	defer func() { userAgentLoadOption = savedLoadOption }()
	userAgentLoadOption = config.WithHTTPClient(smithyhttp.ClientDoFunc(func(r *http.Request) (*http.Response, error) {
		ssoRequests = append(ssoRequests, r.URL.Host+r.URL.Path)
		body := fmt.Sprintf(`{"roleCredentials":{"accessKeyId":"AKID","secretAccessKey":"example-secret-value","sessionToken":"token","expiration":%d}}`,
			time.Now().Add(time.Hour).UnixMilli())
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	}))

	client, err := DefaultClientFactory{}.NewClientWithFipsEndpoint(context.Background(), "us-west-2")
	noError(err)

	assert.Equal(t, "api.ecr-fips.us-west-2.amazonaws.com", ecrRequestHost(t, client))
	assert.Equal(t, []string{"portal.sso.us-west-2.amazonaws.com/federation/credentials"}, ssoRequests)
}

// setAWSEnv clears the listed AWS settings, ignores the shared config files and turns the credential cache off.
func setAWSEnv(t *testing.T) {
	t.Helper()

	for _, name := range []string{
		"AWS_ACCESS_KEY_ID",
		"AWS_ACCESS_KEY",
		"AWS_SECRET_ACCESS_KEY",
		"AWS_SECRET_KEY",
		"AWS_SESSION_TOKEN",
		"AWS_WEB_IDENTITY_TOKEN_FILE",
		"AWS_PROFILE",
		"AWS_DEFAULT_PROFILE",
		"AWS_CA_BUNDLE",
		"AWS_DEFAULTS_MODE",
		"AWS_RETRY_MODE",
		"AWS_USE_FIPS_ENDPOINT",
		"AWS_USE_DUALSTACK_ENDPOINT",
		"AWS_ENDPOINT_URL",
		"AWS_ENDPOINT_URL_ECR",
		"AWS_ENDPOINT_URL_SSO",
	} {
		t.Setenv(name, "")
	}
	t.Setenv("AWS_CONFIG_FILE", os.DevNull)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", os.DevNull)
	t.Setenv("AWS_IGNORE_CONFIGURED_ENDPOINT_URLS", "false")
	t.Setenv("AWS_ECR_DISABLE_CACHE", "true")
}

// ecrRequestHost returns the host of the client's ECR token request, which is recorded and not sent.
func ecrRequestHost(t *testing.T, client Client) string {
	t.Helper()

	var host string
	errRecorded := errors.New("request recorded")
	_, err := client.(*defaultClient).ecrClient.GetAuthorizationToken(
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
	return host
}

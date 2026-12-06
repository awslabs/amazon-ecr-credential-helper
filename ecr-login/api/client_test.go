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
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awscreds "github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	ecrtypes "github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/aws/aws-sdk-go-v2/service/ecrpublic"
	ecrpublictypes "github.com/aws/aws-sdk-go-v2/service/ecrpublic/types"
	"github.com/aws/smithy-go"
	mock_api "github.com/awslabs/amazon-ecr-credential-helper/ecr-login/api/mocks"
	"github.com/awslabs/amazon-ecr-credential-helper/ecr-login/cache"
	mock_cache "github.com/awslabs/amazon-ecr-credential-helper/ecr-login/cache/mocks"
	"github.com/stretchr/testify/assert"
)

const (
	registryID       = "123456789012"
	proxyEndpoint    = "123456789012.dkr.ecr.us-east-1.amazonaws.com"
	expectedUsername = "username"
	expectedPassword = "password"
)

func TestExtractRegistry(t *testing.T) {
	testCases := []struct {
		serverURL string
		registry  *Registry
		hasError  bool
	}{{
		serverURL: "https://123456789012.dkr.ecr.us-east-1.amazonaws.com/v2/blah/blah",
		registry: &Registry{
			ID:      "123456789012",
			FIPS:    false,
			Region:  "us-east-1",
			Service: ServiceECR,
		},
		hasError: false,
	}, {
		serverURL: "123456789012.dkr.ecr.us-west-2.amazonaws.com",
		registry: &Registry{
			ID:      "123456789012",
			FIPS:    false,
			Region:  "us-west-2",
			Service: ServiceECR,
		},
		hasError: false,
	}, {
		// Dual-stack endpoint
		serverURL: "123456789012.dkr-ecr.us-west-2.on.aws",
		registry: &Registry{
			ID:      "123456789012",
			FIPS:    false,
			Region:  "us-west-2",
			Service: ServiceECR,
		},
		hasError: false,
	}, {
		// Dual-stack FIPS endpoint
		serverURL: "123456789012.dkr-ecr-fips.us-west-2.on.aws",
		registry: &Registry{
			ID:      "123456789012",
			FIPS:    true,
			Region:  "us-west-2",
			Service: ServiceECR,
		},
		hasError: false,
	}, {
		serverURL: "210987654321.dkr.ecr.cn-north-1.amazonaws.com.cn/foo",
		registry: &Registry{
			ID:      "210987654321",
			FIPS:    false,
			Region:  "cn-north-1",
			Service: ServiceECR,
		},
		hasError: false,
	}, {
		// IPv6 CN
		serverURL: "210987654321.dkr.ecr.cn-north-1.on.amazonwebservices.com.cn",
		registry: &Registry{
			ID:      "210987654321",
			FIPS:    false,
			Region:  "cn-north-1",
			Service: ServiceECR,
		},
		hasError: false,
	}, {
		serverURL: "210987654321.dkr.ecr.us-iso-east-1.c2s.ic.gov",
		registry: &Registry{
			ID:      "210987654321",
			FIPS:    false,
			Region:  "us-iso-east-1",
			Service: ServiceECR,
		},
		hasError: false,
	}, {
		serverURL: "123456789012.dkr.ecr.us-isob-east-1.sc2s.sgov.gov",
		registry: &Registry{
			ID:      "123456789012",
			FIPS:    false,
			Region:  "us-isob-east-1",
			Service: ServiceECR,
		},
		hasError: false,
	}, {
		serverURL: "123456789012.dkr.ecr.eu-isoe-west-1.cloud.adc-e.uk",
		registry: &Registry{
			ID:      "123456789012",
			FIPS:    false,
			Region:  "eu-isoe-west-1",
			Service: ServiceECR,
		},
		hasError: false,
	}, {
		serverURL: "123456789012.dkr.ecr.us-isof-east-1.csp.hci.ic.gov",
		registry: &Registry{
			ID:      "123456789012",
			FIPS:    false,
			Region:  "us-isof-east-1",
			Service: ServiceECR,
		},
		hasError: false,
	}, {
		// IPv6 GovCloud
		serverURL: "123456789012.dkr-ecr.us-gov-east-1.on.aws",
		registry: &Registry{
			ID:      "123456789012",
			FIPS:    false,
			Region:  "us-gov-east-1",
			Service: ServiceECR,
		},
		hasError: false,
	}, {
		serverURL: "123456789012.dkr.ecr-fips.us-gov-west-1.amazonaws.com",
		registry: &Registry{
			ID:      "123456789012",
			FIPS:    true,
			Region:  "us-gov-west-1",
			Service: ServiceECR,
		},
		hasError: false,
	}, {
		// IPv6 GovCloud FIPS
		serverURL: "123456789012.dkr-ecr-fips.us-gov-east-1.on.aws",
		registry: &Registry{
			ID:      "123456789012",
			FIPS:    true,
			Region:  "us-gov-east-1",
			Service: ServiceECR,
		},
		hasError: false,
	}, {
		serverURL: "123456789012.dkr.ecr.eusc-de-east-1.amazonaws.eu",
		registry: &Registry{
			ID:      "123456789012",
			FIPS:    false,
			Region:  "eusc-de-east-1",
			Service: ServiceECR,
		},
		hasError: false,
	}, {
		serverURL: "https://public.ecr.aws",
		registry: &Registry{
			Service: ServiceECRPublic,
			Name:    "public.ecr.aws",
		},
	}, {
		serverURL: "https://ecr-public.aws.com",
		registry: &Registry{
			Service: ServiceECRPublic,
			Name:    "ecr-public.aws.com",
		},
	}, {
		serverURL: "public.ecr.aws",
		registry: &Registry{
			Service: ServiceECRPublic,
			Name:    "public.ecr.aws",
		},
	}, {
		serverURL: "ecr-public.aws.com",
		registry: &Registry{
			Service: ServiceECRPublic,
			Name:    "ecr-public.aws.com",
		},
	}, {
		serverURL: "https://public.ecr.aws/amazonlinux",
		registry: &Registry{
			Service: ServiceECRPublic,
			Name:    "public.ecr.aws",
		},
	}, {
		serverURL: "https://ecr-public.aws.com/amazonlinux",
		registry: &Registry{
			Service: ServiceECRPublic,
			Name:    "ecr-public.aws.com",
		},
	}, {
		serverURL: ".dkr.ecr.not-real.amazonaws.com",
		hasError:  true,
	}, {
		serverURL: "not.ecr.io",
		hasError:  true,
	}, {
		serverURL: "https://123456789012.dkr.ecr.us-west-2.amazonaws.com.fake.example.com/image:latest",
		hasError:  true,
	}, {
		serverURL: "123456789012.dkr.ecr.us-west-2.amazonaws.com.fake.example.com",
		hasError:  true,
	}, {
		serverURL: "123456789012.dkr.ecr-fips.us-gov-west-1.amazonaws.com.fake.example.com",
		hasError:  true,
	}, {
		serverURL: "210987654321.dkr.ecr.cn-north-1.amazonaws.com.cn.fake.example.com.cn",
		hasError:  true,
	}, {
		// China region IPv6 endpoints are "on.amazonwebservices.com.cn"
		serverURL: "210987654321.dkr.ecr.cn-north-1.on.aws.com.cn",
		hasError:  true,
	}, {
		serverURL: "https://public.ecr.aws.fake.example.com",
		hasError:  true,
	}, {
		serverURL: "public.ecr.aws.fake.example.com",
		hasError:  true,
	}}
	for _, tc := range testCases {
		t.Run(tc.serverURL, func(t *testing.T) {
			registry, err := ExtractRegistry(tc.serverURL)
			if !tc.hasError {
				assert.NoError(t, err, "No error expected")
				assert.EqualValues(t, tc.registry, registry, "Registry should be equal")
			} else {
				assert.Error(t, err, "Expected error")
			}
		})
	}
}

func TestGetAuthConfigSuccess(t *testing.T) {
	ecrClient := &mock_api.MockECRAPI{}
	credentialCache := &mock_cache.MockCredentialsCache{}

	client := &defaultClient{
		ecrClient:       ecrClient,
		credentialCache: credentialCache,
	}

	testProxyEndpoint := proxyEndpointScheme + proxyEndpoint
	authorizationToken := base64.StdEncoding.EncodeToString([]byte(expectedUsername + ":" + expectedPassword))
	expiresAt := time.Now().Add(12 * time.Hour)

	ecrClient.GetAuthorizationTokenFn = func(input *ecr.GetAuthorizationTokenInput) (*ecr.GetAuthorizationTokenOutput, error) {
		assert.NotNil(t, input, "GetAuthorizationToken input")
		assert.Len(t, input.RegistryIds, 1, "GetAuthorizationToken registry IDs len")
		return &ecr.GetAuthorizationTokenOutput{
			AuthorizationData: []ecrtypes.AuthorizationData{{
				ProxyEndpoint:      aws.String(testProxyEndpoint),
				ExpiresAt:          aws.Time(expiresAt),
				AuthorizationToken: aws.String(authorizationToken),
			}},
		}, nil
	}

	authEntry := &cache.AuthEntry{
		ProxyEndpoint:      testProxyEndpoint,
		RequestedAt:        time.Now(),
		ExpiresAt:          expiresAt,
		AuthorizationToken: authorizationToken,
	}

	credentialCache.GetFn = func(_ string) *cache.AuthEntry { return nil }
	credentialCache.SetFn = func(_ string, actual *cache.AuthEntry) {
		compareAuthEntry(t, actual, authEntry)
	}

	auth, err := client.GetCredentials(context.Background(), proxyEndpoint)
	assert.Nil(t, err)
	assert.Equal(t, auth.Username, expectedUsername)
	assert.Equal(t, auth.Password, expectedPassword)
	assert.Equal(t, auth.ProxyEndpoint, testProxyEndpoint)
}

func TestGetAuthConfigNoMatchAuthorizationToken(t *testing.T) {
	ecrClient := &mock_api.MockECRAPI{}
	credentialCache := &mock_cache.MockCredentialsCache{}

	client := &defaultClient{
		ecrClient:       ecrClient,
		credentialCache: credentialCache,
	}

	ecrClient.GetAuthorizationTokenFn = func(input *ecr.GetAuthorizationTokenInput) (*ecr.GetAuthorizationTokenOutput, error) {
		assert.NotNil(t, input, "GetAuthorizationToken input")
		assert.Len(t, input.RegistryIds, 1, "GetAuthorizationToken registry IDs len")
		return &ecr.GetAuthorizationTokenOutput{
			AuthorizationData: []ecrtypes.AuthorizationData{{
				ProxyEndpoint:      aws.String(proxyEndpointScheme + "notproxy"),
				AuthorizationToken: aws.String(base64.StdEncoding.EncodeToString([]byte(expectedUsername + ":" + expectedPassword))),
			}},
		}, nil
	}

	credentialCache.GetFn = func(_ string) *cache.AuthEntry { return nil }

	auth, err := client.GetCredentials(context.Background(), proxyEndpoint)
	assert.NotNil(t, err)
	assert.Nil(t, auth)
}

func TestGetAuthConfigGetCacheSuccess(t *testing.T) {
	ecrClient := &mock_api.MockECRAPI{}
	credentialCache := &mock_cache.MockCredentialsCache{}

	client := &defaultClient{
		ecrClient:       ecrClient,
		credentialCache: credentialCache,
	}

	testProxyEndpoint := proxyEndpointScheme + proxyEndpoint
	authorizationToken := base64.StdEncoding.EncodeToString([]byte(expectedUsername + ":" + expectedPassword))
	expiresAt := time.Now().Add(12 * time.Hour)

	authEntry := &cache.AuthEntry{
		ProxyEndpoint:      testProxyEndpoint,
		ExpiresAt:          expiresAt,
		RequestedAt:        time.Now(),
		AuthorizationToken: authorizationToken,
	}
	credentialCache.GetFn = func(r string) *cache.AuthEntry {
		assert.Equal(t, registryID, r, "get from cache")
		return authEntry
	}

	auth, err := client.GetCredentials(context.Background(), proxyEndpoint)
	assert.Nil(t, err)
	assert.Equal(t, auth.Username, expectedUsername)
	assert.Equal(t, auth.Password, expectedPassword)
	assert.Equal(t, auth.ProxyEndpoint, testProxyEndpoint)
}

func TestGetAuthConfigSuccessInvalidCacheHit(t *testing.T) {
	ecrClient := &mock_api.MockECRAPI{}
	credentialCache := &mock_cache.MockCredentialsCache{}

	client := &defaultClient{
		ecrClient:       ecrClient,
		credentialCache: credentialCache,
	}

	testProxyEndpoint := proxyEndpointScheme + proxyEndpoint
	authorizationToken := base64.StdEncoding.EncodeToString([]byte(expectedUsername + ":" + expectedPassword))
	expiresAt := time.Now().Add(12 * time.Hour)

	ecrClient.GetAuthorizationTokenFn = func(input *ecr.GetAuthorizationTokenInput) (*ecr.GetAuthorizationTokenOutput, error) {
		assert.NotNil(t, input, "GetAuthorizationToken input")
		assert.Len(t, input.RegistryIds, 1, "GetAuthorizationToken registry IDs len")
		return &ecr.GetAuthorizationTokenOutput{
			AuthorizationData: []ecrtypes.AuthorizationData{{
				ProxyEndpoint:      aws.String(testProxyEndpoint),
				ExpiresAt:          aws.Time(expiresAt),
				AuthorizationToken: aws.String(authorizationToken),
			}},
		}, nil
	}

	expiredAuthEntry := &cache.AuthEntry{
		ProxyEndpoint:      testProxyEndpoint,
		RequestedAt:        time.Now().Add(-12 * time.Hour),
		ExpiresAt:          time.Now().Add(-6 * time.Hour),
		AuthorizationToken: authorizationToken,
	}

	authEntry := &cache.AuthEntry{
		ProxyEndpoint:      testProxyEndpoint,
		RequestedAt:        time.Now(),
		ExpiresAt:          expiresAt,
		AuthorizationToken: authorizationToken,
	}

	credentialCache.GetFn = func(r string) *cache.AuthEntry {
		assert.Equal(t, registryID, r, "get from cache")
		return expiredAuthEntry
	}
	credentialCache.SetFn = func(_ string, actual *cache.AuthEntry) {
		compareAuthEntry(t, actual, authEntry)
	}

	auth, err := client.GetCredentials(context.Background(), proxyEndpoint)
	assert.Nil(t, err)
	assert.Equal(t, auth.Username, expectedUsername)
	assert.Equal(t, auth.Password, expectedPassword)
	assert.Equal(t, auth.ProxyEndpoint, testProxyEndpoint)
}

func TestGetAuthConfigBadBase64(t *testing.T) {
	ecrClient := &mock_api.MockECRAPI{}
	credentialCache := &mock_cache.MockCredentialsCache{}

	client := &defaultClient{
		ecrClient:       ecrClient,
		credentialCache: credentialCache,
	}

	ecrClient.GetAuthorizationTokenFn = func(input *ecr.GetAuthorizationTokenInput) (*ecr.GetAuthorizationTokenOutput, error) {
		assert.NotNil(t, input, "GetAuthorizationToken input")
		assert.Len(t, input.RegistryIds, 1, "GetAuthorizationToken registry IDs len")
		return &ecr.GetAuthorizationTokenOutput{
			AuthorizationData: []ecrtypes.AuthorizationData{{
				ProxyEndpoint:      aws.String(proxyEndpointScheme + proxyEndpoint),
				AuthorizationToken: aws.String(expectedUsername + ":" + expectedPassword),
			}},
		}, nil
	}

	credentialCache.GetFn = func(_ string) *cache.AuthEntry { return nil }

	auth, err := client.GetCredentials(context.Background(), proxyEndpoint)
	assert.NotNil(t, err)
	t.Log(err)
	assert.Nil(t, auth)
}

func TestGetAuthConfigMissingResponse(t *testing.T) {
	ecrClient := &mock_api.MockECRAPI{}
	credentialCache := &mock_cache.MockCredentialsCache{}

	client := &defaultClient{
		ecrClient:       ecrClient,
		credentialCache: credentialCache,
	}

	ecrClient.GetAuthorizationTokenFn = func(input *ecr.GetAuthorizationTokenInput) (*ecr.GetAuthorizationTokenOutput, error) {
		assert.NotNil(t, input, "GetAuthorizationToken input")
		assert.Len(t, input.RegistryIds, 1, "GetAuthorizationToken registry IDs len")
		return nil, nil
	}

	credentialCache.GetFn = func(_ string) *cache.AuthEntry { return nil }

	auth, err := client.GetCredentials(context.Background(), proxyEndpoint)
	assert.NotNil(t, err)
	t.Log(err)
	assert.Nil(t, auth)
}

func TestGetAuthConfigECRError(t *testing.T) {
	ecrClient := &mock_api.MockECRAPI{}
	credentialCache := &mock_cache.MockCredentialsCache{}

	client := &defaultClient{
		ecrClient:       ecrClient,
		credentialCache: credentialCache,
	}

	ecrClient.GetAuthorizationTokenFn = func(input *ecr.GetAuthorizationTokenInput) (*ecr.GetAuthorizationTokenOutput, error) {
		assert.NotNil(t, input, "GetAuthorizationToken input")
		assert.Len(t, input.RegistryIds, 1, "GetAuthorizationToken registry IDs len")
		return nil, errors.New("test error")
	}

	credentialCache.GetFn = func(_ string) *cache.AuthEntry { return nil }

	auth, err := client.GetCredentials(context.Background(), proxyEndpoint)
	assert.NotNil(t, err)
	t.Log(err)
	assert.Nil(t, auth)
}

func TestGetAuthConfigSuccessInvalidCacheHitFallback(t *testing.T) {
	ecrClient := &mock_api.MockECRAPI{}
	credentialCache := &mock_cache.MockCredentialsCache{}

	client := &defaultClient{
		ecrClient:       ecrClient,
		credentialCache: credentialCache,
	}

	testProxyEndpoint := proxyEndpointScheme + proxyEndpoint
	authorizationToken := base64.StdEncoding.EncodeToString([]byte(expectedUsername + ":" + expectedPassword))

	ecrClient.GetAuthorizationTokenFn = func(input *ecr.GetAuthorizationTokenInput) (*ecr.GetAuthorizationTokenOutput, error) {
		assert.NotNil(t, input, "GetAuthorizationToken input")
		assert.Len(t, input.RegistryIds, 1, "GetAuthorizationToken registry IDs len")
		return nil, errors.New("service error")
	}

	expiredAuthEntry := &cache.AuthEntry{
		ProxyEndpoint:      testProxyEndpoint,
		RequestedAt:        time.Now().Add(-12 * time.Hour),
		ExpiresAt:          time.Now().Add(-6 * time.Hour),
		AuthorizationToken: authorizationToken,
	}

	credentialCache.GetFn = func(r string) *cache.AuthEntry {
		assert.Equal(t, registryID, r, "get from cache")
		return expiredAuthEntry
	}

	auth, err := client.GetCredentials(context.Background(), proxyEndpoint)
	assert.Nil(t, err)
	assert.Equal(t, auth.Username, expectedUsername)
	assert.Equal(t, auth.Password, expectedPassword)
	assert.Equal(t, auth.ProxyEndpoint, testProxyEndpoint)
}

func TestListCredentialsSuccess(t *testing.T) {
	ecrClient := &mock_api.MockECRAPI{}
	ecrPublicClient := &mock_api.MockECRPublicAPI{}
	credentialCache := &mock_cache.MockCredentialsCache{}

	client := &defaultClient{
		credentialCache: credentialCache,
		ecrClient:       ecrClient,
		ecrPublicClient: ecrPublicClient,
	}

	testProxyEndpoint := proxyEndpointScheme + proxyEndpoint
	authorizationToken := base64.StdEncoding.EncodeToString([]byte(expectedUsername + ":" + expectedPassword))
	expiresAt := time.Now().Add(12 * time.Hour)

	authEntry := &cache.AuthEntry{
		ProxyEndpoint:      testProxyEndpoint,
		RequestedAt:        time.Now(),
		ExpiresAt:          expiresAt,
		AuthorizationToken: authorizationToken,
	}
	authEntries := []*cache.AuthEntry{authEntry}

	ecrClient.GetAuthorizationTokenFn = func(_ *ecr.GetAuthorizationTokenInput) (*ecr.GetAuthorizationTokenOutput, error) {
		return nil, errors.New("test error")
	}
	ecrPublicClient.GetAuthorizationTokenFn = func(_ *ecrpublic.GetAuthorizationTokenInput) (*ecrpublic.GetAuthorizationTokenOutput, error) {
		return nil, errors.New("test error")
	}
	credentialCache.GetFn = func(_ string) *cache.AuthEntry { return nil }
	credentialCache.GetPublicFn = func() *cache.AuthEntry { return nil }
	credentialCache.ListFn = func() []*cache.AuthEntry { return authEntries }

	auths, err := client.ListCredentials(context.Background())
	assert.NoError(t, err)
	assert.NotNil(t, auths)
	assert.Len(t, auths, 1)

	auth := auths[0]
	assert.Equal(t, auth.Username, expectedUsername)
	assert.Equal(t, auth.Password, expectedPassword)
	assert.Equal(t, auth.ProxyEndpoint, testProxyEndpoint)
}

func TestListCredentialsCached(t *testing.T) {
	credentialCache := &mock_cache.MockCredentialsCache{}

	client := &defaultClient{
		credentialCache: credentialCache,
	}

	testProxyEndpoint := proxyEndpointScheme + proxyEndpoint
	authorizationToken := base64.StdEncoding.EncodeToString([]byte(expectedUsername + ":" + expectedPassword))
	expiresAt := time.Now().Add(12 * time.Hour)

	authEntry1 := &cache.AuthEntry{
		ProxyEndpoint:      testProxyEndpoint,
		RequestedAt:        time.Now(),
		ExpiresAt:          expiresAt,
		AuthorizationToken: authorizationToken,
		Service:            cache.ServiceECR,
	}
	authEntry2 := &cache.AuthEntry{
		ProxyEndpoint:      testProxyEndpoint,
		RequestedAt:        time.Now(),
		ExpiresAt:          expiresAt,
		AuthorizationToken: authorizationToken,
		Service:            cache.ServiceECRPublic,
	}
	authEntries := []*cache.AuthEntry{authEntry1, authEntry2}

	credentialCache.GetFn = func(_ string) *cache.AuthEntry { return authEntry1 }
	credentialCache.GetPublicFn = func() *cache.AuthEntry { return authEntry2 }
	credentialCache.ListFn = func() []*cache.AuthEntry { return authEntries }

	auths, err := client.ListCredentials(context.Background())
	assert.NoError(t, err)
	assert.NotNil(t, auths)
	assert.Len(t, auths, 2)

	assert.Equal(t, auths[0].Username, expectedUsername)
	assert.Equal(t, auths[0].Password, expectedPassword)
	assert.Equal(t, auths[0].ProxyEndpoint, testProxyEndpoint)
	assert.Equal(t, auths[1].Username, expectedUsername)
	assert.Equal(t, auths[1].Password, expectedPassword)
	assert.Equal(t, auths[1].ProxyEndpoint, testProxyEndpoint)
}

func TestListCredentialsEmpty(t *testing.T) {
	ecrClient := &mock_api.MockECRAPI{}
	ecrPublicClient := &mock_api.MockECRPublicAPI{}
	credentialCache := &mock_cache.MockCredentialsCache{}

	client := &defaultClient{
		credentialCache: credentialCache,
		ecrClient:       ecrClient,
		ecrPublicClient: ecrPublicClient,
	}

	testProxyEndpoint := proxyEndpointScheme + proxyEndpoint
	authorizationToken := base64.StdEncoding.EncodeToString([]byte(expectedUsername + ":" + expectedPassword))
	expiresAt := time.Now().Add(12 * time.Hour)

	authEntry1 := &cache.AuthEntry{
		ProxyEndpoint:      testProxyEndpoint,
		RequestedAt:        time.Now(),
		ExpiresAt:          expiresAt,
		AuthorizationToken: authorizationToken,
		Service:            cache.ServiceECR,
	}
	authEntry2 := &cache.AuthEntry{
		ProxyEndpoint:      ecrPublicEndpoint(ecrPublicName),
		RequestedAt:        time.Now(),
		ExpiresAt:          expiresAt,
		AuthorizationToken: authorizationToken,
		Service:            cache.ServiceECRPublic,
	}
	authEntries := []*cache.AuthEntry{authEntry1, authEntry2}

	ecrClient.GetAuthorizationTokenFn = func(input *ecr.GetAuthorizationTokenInput) (*ecr.GetAuthorizationTokenOutput, error) {
		assert.NotNil(t, input, "GetAuthorizationToken input")
		assert.Len(t, input.RegistryIds, 0, "GetAuthorizationToken registry IDs len")
		return &ecr.GetAuthorizationTokenOutput{
			AuthorizationData: []ecrtypes.AuthorizationData{{
				ProxyEndpoint:      aws.String(testProxyEndpoint),
				ExpiresAt:          aws.Time(expiresAt),
				AuthorizationToken: aws.String(authorizationToken),
			}},
		}, nil
	}
	ecrPublicClient.GetAuthorizationTokenFn = func(*ecrpublic.GetAuthorizationTokenInput) (*ecrpublic.GetAuthorizationTokenOutput, error) {
		return &ecrpublic.GetAuthorizationTokenOutput{
			AuthorizationData: &ecrpublictypes.AuthorizationData{
				ExpiresAt:          aws.Time(expiresAt),
				AuthorizationToken: aws.String(authorizationToken),
			},
		}, nil
	}
	credentialCache.GetFn = func(_ string) *cache.AuthEntry { return nil }
	credentialCache.GetPublicFn = func() *cache.AuthEntry { return nil }
	credentialCache.ListFn = func() []*cache.AuthEntry { return authEntries }
	setCallCount := 0
	credentialCache.SetFn = func(_ string, _ *cache.AuthEntry) {
		setCallCount++
	}

	auths, err := client.ListCredentials(context.Background())
	assert.NoError(t, err)
	assert.NotNil(t, auths)
	assert.Len(t, auths, 2)
	assert.Equal(t, 2, setCallCount)

	assert.Equal(t, auths[0].Username, expectedUsername)
	assert.Equal(t, auths[0].Password, expectedPassword)
	assert.Equal(t, auths[0].ProxyEndpoint, testProxyEndpoint)
	assert.Equal(t, auths[1].Username, expectedUsername)
	assert.Equal(t, auths[1].Password, expectedPassword)
	assert.Equal(t, auths[1].ProxyEndpoint, ecrPublicEndpoint(ecrPublicName))
}

func TestListCredentialsFetchFailures(t *testing.T) {
	privateErr := errors.New("private ECR unavailable")
	publicErr := errors.New("public ECR unavailable")
	testCases := []struct {
		name    string
		entries []*cache.AuthEntry
	}{
		{name: "empty cache"},
		{
			name:    "malformed cache entry",
			entries: []*cache.AuthEntry{{AuthorizationToken: "invalid:token"}},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			client := &defaultClient{
				ecrClient: &mock_api.MockECRAPI{
					GetAuthorizationTokenFn: func(*ecr.GetAuthorizationTokenInput) (*ecr.GetAuthorizationTokenOutput, error) {
						return nil, privateErr
					},
				},
				ecrPublicClient: &mock_api.MockECRPublicAPI{
					GetAuthorizationTokenFn: func(*ecrpublic.GetAuthorizationTokenInput) (*ecrpublic.GetAuthorizationTokenOutput, error) {
						return nil, publicErr
					},
				},
				credentialCache: &mock_cache.MockCredentialsCache{
					GetFn:       func(string) *cache.AuthEntry { return nil },
					GetPublicFn: func() *cache.AuthEntry { return nil },
					ListFn:      func() []*cache.AuthEntry { return tc.entries },
				},
			}

			auths, err := client.ListCredentials(context.Background())
			assert.Empty(t, auths)
			assert.ErrorIs(t, err, privateErr)
			assert.ErrorIs(t, err, publicErr)
		})
	}
}

func TestListCredentialsPublicDenied(t *testing.T) {
	testProxyEndpoint := proxyEndpointScheme + proxyEndpoint
	authorizationToken := base64.StdEncoding.EncodeToString([]byte(expectedUsername + ":" + expectedPassword))
	var entries []*cache.AuthEntry
	client := &defaultClient{
		ecrClient: &mock_api.MockECRAPI{
			GetAuthorizationTokenFn: func(*ecr.GetAuthorizationTokenInput) (*ecr.GetAuthorizationTokenOutput, error) {
				return &ecr.GetAuthorizationTokenOutput{
					AuthorizationData: []ecrtypes.AuthorizationData{{
						ProxyEndpoint:      aws.String(testProxyEndpoint),
						AuthorizationToken: aws.String(authorizationToken),
						ExpiresAt:          aws.Time(time.Now().Add(12 * time.Hour)),
					}},
				}, nil
			},
		},
		ecrPublicClient: &mock_api.MockECRPublicAPI{
			GetAuthorizationTokenFn: func(*ecrpublic.GetAuthorizationTokenInput) (*ecrpublic.GetAuthorizationTokenOutput, error) {
				return nil, &smithy.GenericAPIError{Code: "AccessDeniedException", Message: "access denied"}
			},
		},
		credentialCache: &mock_cache.MockCredentialsCache{
			GetFn:       func(string) *cache.AuthEntry { return nil },
			GetPublicFn: func() *cache.AuthEntry { return nil },
			SetFn:       func(_ string, entry *cache.AuthEntry) { entries = append(entries, entry) },
			ListFn:      func() []*cache.AuthEntry { return entries },
		},
	}

	auths, err := client.ListCredentials(context.Background())
	assert.NoError(t, err)
	assert.Equal(t, []*Auth{{
		Username:      expectedUsername,
		Password:      expectedPassword,
		ProxyEndpoint: testProxyEndpoint,
	}}, auths)
}

func TestListCredentialsEmptyResult(t *testing.T) {
	publicErr := errors.New("public ECR unavailable")
	testCases := []struct {
		name      string
		publicErr error
	}{
		{name: "both fetches succeed"},
		{name: "public fetch fails", publicErr: publicErr},
	}
	authorizationToken := base64.StdEncoding.EncodeToString([]byte(expectedUsername + ":" + expectedPassword))
	expiresAt := time.Now().Add(12 * time.Hour)

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			client := &defaultClient{
				ecrClient: &mock_api.MockECRAPI{
					GetAuthorizationTokenFn: func(*ecr.GetAuthorizationTokenInput) (*ecr.GetAuthorizationTokenOutput, error) {
						return &ecr.GetAuthorizationTokenOutput{
							AuthorizationData: []ecrtypes.AuthorizationData{{
								ProxyEndpoint:      aws.String(proxyEndpointScheme + proxyEndpoint),
								AuthorizationToken: aws.String(authorizationToken),
								ExpiresAt:          aws.Time(expiresAt),
							}},
						}, nil
					},
				},
				ecrPublicClient: &mock_api.MockECRPublicAPI{
					GetAuthorizationTokenFn: func(*ecrpublic.GetAuthorizationTokenInput) (*ecrpublic.GetAuthorizationTokenOutput, error) {
						if tc.publicErr != nil {
							return nil, tc.publicErr
						}
						return &ecrpublic.GetAuthorizationTokenOutput{
							AuthorizationData: &ecrpublictypes.AuthorizationData{
								AuthorizationToken: aws.String(authorizationToken),
								ExpiresAt:          aws.Time(expiresAt),
							},
						}, nil
					},
				},
				credentialCache: cache.NewNullCredentialsCache(),
			}

			auths, err := client.ListCredentials(context.Background())
			assert.Empty(t, auths)
			if tc.publicErr != nil {
				assert.ErrorIs(t, err, tc.publicErr)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestListCredentialsBadBase64AuthToken(t *testing.T) {
	ecrClient := &mock_api.MockECRAPI{}
	ecrPublicClient := &mock_api.MockECRPublicAPI{}
	credentialCache := &mock_cache.MockCredentialsCache{}

	client := &defaultClient{
		credentialCache: credentialCache,
		ecrClient:       ecrClient,
		ecrPublicClient: ecrPublicClient,
	}

	testProxyEndpoint := proxyEndpointScheme + proxyEndpoint
	expiresAt := time.Now().Add(12 * time.Hour)

	emptyCache := []*cache.AuthEntry{}
	credentialCache.ListFn = func() []*cache.AuthEntry { return emptyCache }
	credentialCache.GetFn = func(_ string) *cache.AuthEntry { return nil }
	credentialCache.GetPublicFn = func() *cache.AuthEntry { return nil }

	ecrClient.GetAuthorizationTokenFn = func(input *ecr.GetAuthorizationTokenInput) (*ecr.GetAuthorizationTokenOutput, error) {
		assert.NotNil(t, input, "GetAuthorizationToken input")
		assert.Len(t, input.RegistryIds, 0, "GetAuthorizationToken registry IDs len")
		return &ecr.GetAuthorizationTokenOutput{
			AuthorizationData: []ecrtypes.AuthorizationData{{
				ProxyEndpoint:      aws.String(testProxyEndpoint),
				ExpiresAt:          aws.Time(expiresAt),
				AuthorizationToken: aws.String("invalid:token"),
			}},
		}, nil
	}
	ecrPublicClient.GetAuthorizationTokenFn = func(_ *ecrpublic.GetAuthorizationTokenInput) (*ecrpublic.GetAuthorizationTokenOutput, error) {
		return nil, errors.New("test error")
	}

	auths, err := client.ListCredentials(context.Background())
	assert.ErrorContains(t, err, "invalid token")
	assert.NotNil(t, auths)
	assert.Empty(t, auths)
}

func TestListCredentialsInvalidAuthToken(t *testing.T) {
	ecrClient := &mock_api.MockECRAPI{}
	ecrPublicClient := &mock_api.MockECRPublicAPI{}
	credentialCache := &mock_cache.MockCredentialsCache{}

	client := &defaultClient{
		credentialCache: credentialCache,
		ecrClient:       ecrClient,
		ecrPublicClient: ecrPublicClient,
	}

	testProxyEndpoint := proxyEndpointScheme + proxyEndpoint
	expiresAt := time.Now().Add(12 * time.Hour)

	emptyCache := []*cache.AuthEntry{}
	credentialCache.ListFn = func() []*cache.AuthEntry { return emptyCache }
	credentialCache.GetFn = func(_ string) *cache.AuthEntry { return nil }
	credentialCache.GetPublicFn = func() *cache.AuthEntry { return nil }

	ecrClient.GetAuthorizationTokenFn = func(input *ecr.GetAuthorizationTokenInput) (*ecr.GetAuthorizationTokenOutput, error) {
		assert.NotNil(t, input, "GetAuthorizationToken input")
		assert.Len(t, input.RegistryIds, 0, "GetAuthorizationToken registry IDs len")
		return &ecr.GetAuthorizationTokenOutput{
			AuthorizationData: []ecrtypes.AuthorizationData{{
				ProxyEndpoint:      aws.String(testProxyEndpoint),
				ExpiresAt:          aws.Time(expiresAt),
				AuthorizationToken: aws.String("invalidtoken"),
			}},
		}, nil
	}
	ecrPublicClient.GetAuthorizationTokenFn = func(_ *ecrpublic.GetAuthorizationTokenInput) (*ecrpublic.GetAuthorizationTokenOutput, error) {
		return nil, errors.New("test error")
	}

	auths, err := client.ListCredentials(context.Background())
	assert.ErrorContains(t, err, "invalid token")
	assert.NotNil(t, auths)
	assert.Empty(t, auths)
}

func compareAuthEntry(t *testing.T, actual *cache.AuthEntry, expected *cache.AuthEntry) {
	assert.NotNil(t, actual)
	assert.Equal(t, expected.AuthorizationToken, actual.AuthorizationToken)
	assert.Equal(t, expected.ProxyEndpoint, actual.ProxyEndpoint)
	assert.Equal(t, expected.ExpiresAt, actual.ExpiresAt)
	assert.WithinDuration(t, expected.RequestedAt, actual.RequestedAt, 5*time.Second)
}

func TestSanitizeURLError(t *testing.T) {
	sensitiveURL := "https://ecr.amazonaws.com/v2/auth?token=secret-token-12345&session=abc123"
	expectedURL := "https://ecr.amazonaws.com/v2/auth?session=redacted&token=redacted"

	testCases := []struct {
		name      string
		inputErr  error
		expectNil bool
		checkFunc func(t *testing.T, result error)
	}{
		{
			name:      "nil error returns nil",
			inputErr:  nil,
			expectNil: true,
		},
		{
			name:     "non-url.Error passes through unchanged",
			inputErr: errors.New("some other error"),
			checkFunc: func(t *testing.T, result error) {
				assert.Equal(t, "some other error", result.Error())
			},
		},
		{
			name: "url.Error URL is sanitized",
			inputErr: &url.Error{
				Op:  "Get",
				URL: sensitiveURL,
				Err: errors.New("connection refused"),
			},
			checkFunc: func(t *testing.T, result error) {
				var urlErr *url.Error
				assert.True(t, errors.As(result, &urlErr))
				assert.Equal(t, "Get", urlErr.Op)
				assert.Equal(t, expectedURL, urlErr.URL)
				assert.Equal(t, "connection refused", urlErr.Err.Error())
				assert.NotContains(t, result.Error(), "secret-token-12345")
				assert.NotContains(t, result.Error(), "abc123")
			},
		},
		{
			name: "wrapped url.Error is sanitized",
			inputErr: fmt.Errorf("failed to call service: %w", &url.Error{
				Op:  "Post",
				URL: sensitiveURL,
				Err: errors.New("timeout"),
			}),
			checkFunc: func(t *testing.T, result error) {
				var urlErr *url.Error
				assert.True(t, errors.As(result, &urlErr))
				assert.Equal(t, expectedURL, urlErr.URL)
				assert.NotContains(t, result.Error(), "secret-token-12345")
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := sanitizeURLError(tc.inputErr)

			if tc.expectNil {
				assert.Nil(t, result)
				return
			}

			assert.NotNil(t, result)
			if tc.checkFunc != nil {
				tc.checkFunc(t, result)
			}
		})
	}
}

func TestECRClientWrapper(t *testing.T) {
	sensitiveURL := "https://ecr.amazonaws.com/v2/auth?token=secret-token-12345"

	t.Run("sanitizes url.Error", func(t *testing.T) {
		urlErr := &url.Error{
			Op:  "Post",
			URL: sensitiveURL,
			Err: errors.New("connection refused"),
		}
		mock := &mock_api.MockECRAPI{
			GetAuthorizationTokenFn: func(_ *ecr.GetAuthorizationTokenInput) (*ecr.GetAuthorizationTokenOutput, error) {
				return nil, urlErr
			},
		}
		client := NewECRClientWrapper(mock)

		_, err := client.GetAuthorizationToken(context.Background(), &ecr.GetAuthorizationTokenInput{})

		assert.Error(t, err)
		assert.NotContains(t, err.Error(), sensitiveURL)
		assert.NotContains(t, err.Error(), "secret-token-12345")
		assert.Contains(t, err.Error(), "Post")
		assert.Contains(t, err.Error(), "connection refused")

		// Verify it's still a url.Error
		var resultURLErr *url.Error
		assert.True(t, errors.As(err, &resultURLErr))
	})

	t.Run("passes through non-url.Error unchanged", func(t *testing.T) {
		regularErr := errors.New("some other error")
		mock := &mock_api.MockECRAPI{
			GetAuthorizationTokenFn: func(_ *ecr.GetAuthorizationTokenInput) (*ecr.GetAuthorizationTokenOutput, error) {
				return nil, regularErr
			},
		}
		client := NewECRClientWrapper(mock)

		_, err := client.GetAuthorizationToken(context.Background(), &ecr.GetAuthorizationTokenInput{})

		assert.Equal(t, regularErr, err)
	})

	t.Run("returns nil error when no error", func(t *testing.T) {
		mock := &mock_api.MockECRAPI{
			GetAuthorizationTokenFn: func(_ *ecr.GetAuthorizationTokenInput) (*ecr.GetAuthorizationTokenOutput, error) {
				return nil, nil
			},
		}
		client := NewECRClientWrapper(mock)

		_, err := client.GetAuthorizationToken(context.Background(), &ecr.GetAuthorizationTokenInput{})

		assert.NoError(t, err)
	})
}

func TestECRPublicClientWrapper(t *testing.T) {
	sensitiveURL := "https://api.ecr-public.us-east-1.amazonaws.com/?token=secret-token-12345"

	t.Run("sanitizes url.Error", func(t *testing.T) {
		urlErr := &url.Error{
			Op:  "Post",
			URL: sensitiveURL,
			Err: errors.New("connection refused"),
		}
		mock := &mock_api.MockECRPublicAPI{
			GetAuthorizationTokenFn: func(_ *ecrpublic.GetAuthorizationTokenInput) (*ecrpublic.GetAuthorizationTokenOutput, error) {
				return nil, urlErr
			},
		}
		client := NewECRPublicClientWrapper(mock)

		_, err := client.GetAuthorizationToken(context.Background(), &ecrpublic.GetAuthorizationTokenInput{})

		assert.Error(t, err)
		assert.NotContains(t, err.Error(), sensitiveURL)
		assert.NotContains(t, err.Error(), "secret-token-12345")
		assert.Contains(t, err.Error(), "Post")
		assert.Contains(t, err.Error(), "connection refused")

		// Verify it's still a url.Error
		var resultURLErr *url.Error
		assert.True(t, errors.As(err, &resultURLErr))
	})

	t.Run("passes through non-url.Error unchanged", func(t *testing.T) {
		regularErr := errors.New("some other error")
		mock := &mock_api.MockECRPublicAPI{
			GetAuthorizationTokenFn: func(_ *ecrpublic.GetAuthorizationTokenInput) (*ecrpublic.GetAuthorizationTokenOutput, error) {
				return nil, regularErr
			},
		}
		client := NewECRPublicClientWrapper(mock)

		_, err := client.GetAuthorizationToken(context.Background(), &ecrpublic.GetAuthorizationTokenInput{})

		assert.Equal(t, regularErr, err)
	})

	t.Run("returns nil error when no error", func(t *testing.T) {
		mock := &mock_api.MockECRPublicAPI{
			GetAuthorizationTokenFn: func(_ *ecrpublic.GetAuthorizationTokenInput) (*ecrpublic.GetAuthorizationTokenOutput, error) {
				return nil, nil
			},
		}
		client := NewECRPublicClientWrapper(mock)

		_, err := client.GetAuthorizationToken(context.Background(), &ecrpublic.GetAuthorizationTokenInput{})

		assert.NoError(t, err)
	})
}

func TestContextCancel(t *testing.T) {
	// Start an HTTP server that accepts connections but never responds,
	// simulating a hanging endpoint for both credential retrieval and
	// ECR API calls.
	testDone := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-testDone:
		}
	}))
	defer server.Close()
	defer close(testDone)

	// setupEnv directs the SDK's credential chain to the test server
	// and disables all other credential sources.
	setupEnv := func(t *testing.T) {
		t.Helper()
		t.Setenv("AWS_CONTAINER_CREDENTIALS_FULL_URI", server.URL+"/creds")
		t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
		t.Setenv("AWS_CONFIG_FILE", os.DevNull)
		t.Setenv("AWS_SHARED_CREDENTIALS_FILE", os.DevNull)
		t.Setenv("AWS_ACCESS_KEY_ID", "")
		t.Setenv("AWS_SECRET_ACCESS_KEY", "")
	}

	factory := DefaultClientFactory{}

	// Each subtest creates a client via a different factory method and
	// verifies that a cancelled context is respected. The context is
	// pre-cancelled so behaviour is deterministic — BuildCredentialsCache
	// calls Retrieve(ctx) eagerly, so a live context would block on the
	// hanging server.

	t.Run("NewClientFromRegion", func(t *testing.T) {
		setupEnv(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		client, err := factory.NewClientFromRegion(ctx, "us-east-1")
		assert.NoError(t, err)
		assert.NotNil(t, client)
		auth, err := client.GetCredentials(ctx, proxyEndpoint)
		assert.Nil(t, auth)
		assert.ErrorIs(t, err, context.Canceled)
	})

	t.Run("NewClientWithFipsEndpoint", func(t *testing.T) {
		setupEnv(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		client, err := factory.NewClientWithFipsEndpoint(ctx, "us-east-1")
		assert.NoError(t, err)
		assert.NotNil(t, client)
		auth, err := client.GetCredentials(ctx, proxyEndpoint)
		assert.Nil(t, auth)
		assert.ErrorIs(t, err, context.Canceled)
	})

	t.Run("NewClientWithDefaults", func(t *testing.T) {
		setupEnv(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		client, err := factory.NewClientWithDefaults(ctx)
		assert.NoError(t, err)
		assert.NotNil(t, client)
		auth, err := client.GetCredentials(ctx, proxyEndpoint)
		assert.Nil(t, auth)
		assert.ErrorIs(t, err, context.Canceled)
	})

	t.Run("GetCredentials", func(t *testing.T) {
		awsCfg := aws.Config{
			Region:      "us-east-1",
			Credentials: awscreds.NewStaticCredentialsProvider("AKID", "SECRET", "TOKEN"),
		}
		ecrClient := ecr.NewFromConfig(awsCfg, func(o *ecr.Options) {
			o.BaseEndpoint = aws.String(server.URL)
		})
		credentialCache := &mock_cache.MockCredentialsCache{
			GetFn: func(_ string) *cache.AuthEntry { return nil },
		}
		client := &defaultClient{
			ecrClient:       ecrClient,
			credentialCache: credentialCache,
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		auth, err := client.GetCredentials(ctx, proxyEndpoint)
		assert.Nil(t, auth)
		assert.ErrorIs(t, err, context.Canceled)
	})
}

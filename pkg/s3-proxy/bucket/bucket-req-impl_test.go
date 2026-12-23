//go:build unit

package bucket

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/oxyno-zeta/s3-proxy/pkg/s3-proxy/authx/models"
	"github.com/oxyno-zeta/s3-proxy/pkg/s3-proxy/config"
	"github.com/oxyno-zeta/s3-proxy/pkg/s3-proxy/log"
	responsehandler "github.com/oxyno-zeta/s3-proxy/pkg/s3-proxy/response-handler"
	responsehandlermocks "github.com/oxyno-zeta/s3-proxy/pkg/s3-proxy/response-handler/mocks"
	responsehandlermodels "github.com/oxyno-zeta/s3-proxy/pkg/s3-proxy/response-handler/models"
	"github.com/oxyno-zeta/s3-proxy/pkg/s3-proxy/s3client"
	s3clientmocks "github.com/oxyno-zeta/s3-proxy/pkg/s3-proxy/s3client/mocks"
	"github.com/oxyno-zeta/s3-proxy/pkg/s3-proxy/webhook"
	wmocks "github.com/oxyno-zeta/s3-proxy/pkg/s3-proxy/webhook/mocks"
)

func Test_transformS3Entries(t *testing.T) {
	now := time.Now()
	type args struct {
		s3Entries           []*s3client.ListElementOutput
		rctx                *bucketReqImpl
		bucketRootPrefixKey string
	}
	tests := []struct {
		name string
		args args
		want []*responsehandlermodels.Entry
	}{
		{
			name: "Empty list",
			args: args{
				s3Entries:           []*s3client.ListElementOutput{},
				rctx:                &bucketReqImpl{},
				bucketRootPrefixKey: "prefix/",
			},
			want: []*responsehandlermodels.Entry{},
		},
		{
			name: "List",
			args: args{
				s3Entries: []*s3client.ListElementOutput{
					{
						Type:         s3client.FileType,
						ETag:         "etag",
						Name:         "name",
						LastModified: now,
						Size:         300,
						Key:          "key",
					},
				},
				rctx: &bucketReqImpl{
					mountPath: "mount/",
				},
				bucketRootPrefixKey: "prefix/",
			},
			want: []*responsehandlermodels.Entry{
				{
					Type:         s3client.FileType,
					ETag:         "etag",
					Name:         "name",
					LastModified: now,
					Size:         300,
					Key:          "key",
					Path:         "mount/key",
				},
			},
		},
		{
			name: "/ in bucket prefix key",
			args: args{
				s3Entries: []*s3client.ListElementOutput{
					{
						Type:         s3client.FileType,
						ETag:         "etag",
						Name:         "name",
						LastModified: now,
						Size:         300,
						Key:          "key",
					},
				},
				rctx: &bucketReqImpl{
					mountPath: "mount/",
				},
				bucketRootPrefixKey: "/",
			},
			want: []*responsehandlermodels.Entry{
				{
					Type:         s3client.FileType,
					ETag:         "etag",
					Name:         "name",
					LastModified: now,
					Size:         300,
					Key:          "key",
					Path:         "mount/key",
				},
			},
		},
		{
			name: "/ in bucket prefix key and in mount path",
			args: args{
				s3Entries: []*s3client.ListElementOutput{
					{
						Type:         s3client.FileType,
						ETag:         "etag",
						Name:         "name",
						LastModified: now,
						Size:         300,
						Key:          "key",
					},
				},
				rctx: &bucketReqImpl{
					mountPath: "/",
				},
				bucketRootPrefixKey: "/",
			},
			want: []*responsehandlermodels.Entry{
				{
					Type:         s3client.FileType,
					ETag:         "etag",
					Name:         "name",
					LastModified: now,
					Size:         300,
					Key:          "key",
					Path:         "/key",
				},
			},
		},
		{
			name: "/ in bucket prefix key and empty mount path",
			args: args{
				s3Entries: []*s3client.ListElementOutput{
					{
						Type:         s3client.FileType,
						ETag:         "etag",
						Name:         "name",
						LastModified: now,
						Size:         300,
						Key:          "key",
					},
				},
				rctx: &bucketReqImpl{
					mountPath: "",
				},
				bucketRootPrefixKey: "/",
			},
			want: []*responsehandlermodels.Entry{
				{
					Type:         s3client.FileType,
					ETag:         "etag",
					Name:         "name",
					LastModified: now,
					Size:         300,
					Key:          "key",
					Path:         "key",
				},
			},
		},
		{
			name: "ensure end / is added on folder type",
			args: args{
				s3Entries: []*s3client.ListElementOutput{
					{
						Type:         s3client.FolderType,
						ETag:         "etag",
						Name:         "name",
						LastModified: now,
						Size:         300,
						Key:          "key",
					},
				},
				rctx: &bucketReqImpl{
					mountPath: "mount/",
				},
				bucketRootPrefixKey: "/",
			},
			want: []*responsehandlermodels.Entry{
				{
					Type:         s3client.FolderType,
					ETag:         "etag",
					Name:         "name",
					LastModified: now,
					Size:         300,
					Key:          "key",
					Path:         "mount/key/",
				},
			},
		},
		{
			name: "ensure end / isn't added on folder type",
			args: args{
				s3Entries: []*s3client.ListElementOutput{
					{
						Type:         s3client.FolderType,
						ETag:         "etag",
						Name:         "name",
						LastModified: now,
						Size:         300,
						Key:          "key/",
					},
				},
				rctx: &bucketReqImpl{
					mountPath: "mount/",
				},
				bucketRootPrefixKey: "/",
			},
			want: []*responsehandlermodels.Entry{
				{
					Type:         s3client.FolderType,
					ETag:         "etag",
					Name:         "name",
					LastModified: now,
					Size:         300,
					Key:          "key/",
					Path:         "mount/key/",
				},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := transformS3Entries(tt.args.s3Entries, tt.args.rctx, tt.args.bucketRootPrefixKey)

			assert.Equal(t, tt.want, got)
		})
	}
}

func Test_requestContext_Delete(t *testing.T) {
	type responseHandlerDeleteMockResult struct {
		input *responsehandlermodels.DeleteInput
		times int
	}
	type responseHandlerInternalServerErrorMockResult struct {
		input2 error
		times  int
	}
	type s3ClientDeleteObjectMockResult struct {
		input2 string
		res    *s3client.ResultInfo
		err    error
		times  int
	}
	type webhookManagerManageDeleteHooksMockResult struct {
		input2 string
		input3 string
		input4 *webhook.S3Metadata
		times  int
	}
	type fields struct {
		targetCfg *config.TargetConfig
		mountPath string
	}
	type args struct {
		requestPath string
	}
	tests := []struct {
		name                                         string
		fields                                       fields
		args                                         args
		s3clManagerClientForTargetMockInput          string
		responseHandlerDeleteMockResultTimes         responseHandlerDeleteMockResult
		responseHandlerInternalServerErrorMockResult responseHandlerInternalServerErrorMockResult
		s3ClientDeleteObjectMockResult               s3ClientDeleteObjectMockResult
		webhookManagerManageDeleteHooksMockResult    webhookManagerManageDeleteHooksMockResult
	}{
		{
			name: "Can't delete a directory with empty request path",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Bucket: &config.BucketConfig{Prefix: "/"},
				},
				mountPath: "/mount",
			},
			args: args{requestPath: ""},
			responseHandlerInternalServerErrorMockResult: responseHandlerInternalServerErrorMockResult{
				input2: ErrRemovalFolder,
				times:  1,
			},
		},
		{
			name: "Can't delete a directory",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Bucket: &config.BucketConfig{Prefix: "/"},
				},
				mountPath: "/mount",
			},
			args: args{requestPath: "/directory/"},
			responseHandlerInternalServerErrorMockResult: responseHandlerInternalServerErrorMockResult{
				input2: ErrRemovalFolder,
				times:  1,
			},
		},
		{
			name: "Can't delete file because of error",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name:   "bucket",
					Bucket: &config.BucketConfig{Prefix: "/"},
				},
				mountPath: "/mount",
			},
			args:                                args{requestPath: "/file"},
			s3clManagerClientForTargetMockInput: "bucket",
			s3ClientDeleteObjectMockResult: s3ClientDeleteObjectMockResult{
				input2: "/file",
				err:    errors.New("fake error"),
				times:  1,
			},
			responseHandlerInternalServerErrorMockResult: responseHandlerInternalServerErrorMockResult{
				input2: errors.New("fake error"),
				times:  1,
			},
		},
		{
			name: "Delete file succeed",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name:   "bucket",
					Bucket: &config.BucketConfig{Prefix: "/"},
				},
				mountPath: "/mount",
			},
			args:                                args{requestPath: "/file"},
			s3clManagerClientForTargetMockInput: "bucket",
			s3ClientDeleteObjectMockResult: s3ClientDeleteObjectMockResult{
				input2: "/file",
				res: &s3client.ResultInfo{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			webhookManagerManageDeleteHooksMockResult: webhookManagerManageDeleteHooksMockResult{
				input2: "bucket",
				input3: "/file",
				input4: &webhook.S3Metadata{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			responseHandlerDeleteMockResultTimes: responseHandlerDeleteMockResult{
				input: &responsehandlermodels.DeleteInput{Key: "/file"},
				times: 1,
			},
		},
		{
			name: "Delete succeed with rewrite key",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name:   "bucket",
					Bucket: &config.BucketConfig{Prefix: "/"},
					KeyRewriteList: []*config.TargetKeyRewriteConfig{{
						SourceRegex: regexp.MustCompile("^/file$"),
						Target:      "/fake/file2",
						TargetType:  config.RegexTargetKeyRewriteTargetType,
					}},
				},
				mountPath: "/mount",
			},
			args:                                args{requestPath: "/file"},
			s3clManagerClientForTargetMockInput: "bucket",
			s3ClientDeleteObjectMockResult: s3ClientDeleteObjectMockResult{
				input2: "/fake/file2",
				res: &s3client.ResultInfo{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			webhookManagerManageDeleteHooksMockResult: webhookManagerManageDeleteHooksMockResult{
				input2: "bucket",
				input3: "/file",
				input4: &webhook.S3Metadata{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			responseHandlerDeleteMockResultTimes: responseHandlerDeleteMockResult{
				input: &responsehandlermodels.DeleteInput{Key: "/fake/file2"},
				times: 1,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create go mock controller
			ctrl := gomock.NewController(t)

			// Create mocks
			resHandlerMock := responsehandlermocks.NewMockResponseHandler(ctrl)
			webhookManagerMock := wmocks.NewMockManager(ctrl)
			s3ClientMock := s3clientmocks.NewMockClient(ctrl)
			s3clManagerMock := s3clientmocks.NewMockManager(ctrl)

			// Create context
			ctx := context.TODO()

			// Add response handler to context
			ctx = responsehandler.SetResponseHandlerInContext(ctx, resHandlerMock)

			// Add logger to context
			ctx = log.SetLoggerInContext(ctx, log.NewLogger())

			resHandlerMock.EXPECT().
				InternalServerError(gomock.Any(), tt.responseHandlerInternalServerErrorMockResult.input2).
				Times(tt.responseHandlerInternalServerErrorMockResult.times)
			resHandlerMock.EXPECT().Delete(
				gomock.Any(),
				tt.responseHandlerDeleteMockResultTimes.input,
			).Times(tt.responseHandlerDeleteMockResultTimes.times)

			s3ClientMock.EXPECT().
				DeleteObject(ctx, tt.s3ClientDeleteObjectMockResult.input2).
				Return(
					tt.s3ClientDeleteObjectMockResult.res,
					tt.s3ClientDeleteObjectMockResult.err,
				).
				Times(tt.s3ClientDeleteObjectMockResult.times)

			s3clManagerMock.EXPECT().
				GetClientForTarget(tt.s3clManagerClientForTargetMockInput).
				AnyTimes().
				Return(s3ClientMock)

			webhookManagerMock.EXPECT().
				ManageDELETEHooks(
					ctx,
					tt.webhookManagerManageDeleteHooksMockResult.input2,
					tt.webhookManagerManageDeleteHooksMockResult.input3,
					tt.webhookManagerManageDeleteHooksMockResult.input4,
				).
				Times(tt.webhookManagerManageDeleteHooksMockResult.times)

			rctx := &bucketReqImpl{
				s3ClientManager: s3clManagerMock,
				webhookManager:  webhookManagerMock,
				targetCfg:       tt.fields.targetCfg,
				mountPath:       tt.fields.mountPath,
			}
			rctx.Delete(ctx, tt.args.requestPath)
		})
	}
}

func Test_requestContext_Put(t *testing.T) {
	type responseHandlerPutMockResult struct {
		input *responsehandlermodels.PutInput
		times int
	}
	type responseHandlerErrorsMockResult struct {
		input2 error
		times  int
	}
	type s3ClientPutObjectMockResult struct {
		input2 *s3client.PutInput
		res    *s3client.ResultInfo
		err    error
		times  int
	}
	type s3ClientHeadObjectMockResult struct {
		input2 string
		err    error
		res    *s3client.HeadOutput
		times  int
	}
	type webhookManagerManagePutHooksMockResult struct {
		input2 string
		input3 string
		input4 *webhook.PutInputMetadata
		input5 *webhook.S3Metadata
		times  int
	}
	type fields struct {
		targetCfg *config.TargetConfig
		mountPath string
	}
	type args struct {
		inp *PutInput
	}
	tests := []struct {
		name                                         string
		fields                                       fields
		args                                         args
		responseHandlerInternalServerErrorMockResult responseHandlerErrorsMockResult
		responseHandlerForbiddenErrorMockResult      responseHandlerErrorsMockResult
		responseHandlerPutMockResultTimes            responseHandlerPutMockResult
		s3clManagerClientForTargetMockInput          string
		s3ClientHeadObjectMockResult                 s3ClientHeadObjectMockResult
		s3ClientPutObjectMockResult                  s3ClientPutObjectMockResult
		webhookManagerManagePutHooksMockResult       webhookManagerManagePutHooksMockResult
	}{
		{
			name: "should fail when put object failed and no put configuration exists",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Bucket:  &config.BucketConfig{Prefix: "/"},
					Actions: &config.ActionsConfig{},
				},
				mountPath: "/mount",
			},
			args: args{
				inp: &PutInput{
					RequestPath: "/test",
					Filename:    "file",
					Body:        nil,
					ContentType: "content-type",
				},
			},
			s3ClientPutObjectMockResult: s3ClientPutObjectMockResult{
				err: errors.New("test"),
				input2: &s3client.PutInput{
					Key:         "/test/file",
					ContentType: "content-type",
				},
				times: 1,
			},
			responseHandlerInternalServerErrorMockResult: responseHandlerErrorsMockResult{
				input2: errors.New("test"),
				times:  1,
			},
		},
		{
			name: "should fail when put object failed and put configuration exists with allow override",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Bucket: &config.BucketConfig{Prefix: "/"},
					Actions: &config.ActionsConfig{
						PUT: &config.PutActionConfig{
							Config: &config.PutActionConfigConfig{
								Metadata: map[string]string{
									"testkey": "testvalue",
								},
								StorageClass:  "storage-class",
								AllowOverride: true,
							},
						},
					},
				},
				mountPath: "/mount",
			},
			args: args{
				inp: &PutInput{
					RequestPath: "/test",
					Filename:    "file",
					Body:        nil,
					ContentType: "content-type",
				},
			},
			s3ClientPutObjectMockResult: s3ClientPutObjectMockResult{
				err: errors.New("test"),
				input2: &s3client.PutInput{
					Key:         "/test/file",
					ContentType: "content-type",
					Metadata: map[string]string{
						"testkey": "testvalue",
					},
					StorageClass: "storage-class",
				},
				times: 1,
			},
			responseHandlerInternalServerErrorMockResult: responseHandlerErrorsMockResult{
				input2: errors.New("test"),
				times:  1,
			},
		},
		{
			name: "should be ok with allow override",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name:   "name",
					Bucket: &config.BucketConfig{Prefix: "/"},
					Actions: &config.ActionsConfig{
						PUT: &config.PutActionConfig{
							Config: &config.PutActionConfigConfig{
								Metadata: map[string]string{
									"testkey": "testvalue",
								},
								StorageClass:  "storage-class",
								AllowOverride: true,
							},
						},
					},
				},
				mountPath: "/mount",
			},
			args: args{
				inp: &PutInput{
					RequestPath: "/test",
					Filename:    "file",
					Body:        nil,
					ContentType: "content-type",
					ContentSize: 1,
				},
			},
			s3ClientPutObjectMockResult: s3ClientPutObjectMockResult{
				input2: &s3client.PutInput{
					Key:         "/test/file",
					ContentType: "content-type",
					ContentSize: 1,
					Metadata: map[string]string{
						"testkey": "testvalue",
					},
					StorageClass: "storage-class",
				},
				res: &s3client.ResultInfo{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			webhookManagerManagePutHooksMockResult: webhookManagerManagePutHooksMockResult{
				input2: "name",
				input3: "/test",
				input4: &webhook.PutInputMetadata{
					Filename:    "file",
					ContentType: "content-type",
					ContentSize: 1,
				},
				input5: &webhook.S3Metadata{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			s3clManagerClientForTargetMockInput: "name",
			responseHandlerPutMockResultTimes: responseHandlerPutMockResult{
				input: &responsehandlermodels.PutInput{
					Key:          "/test/file",
					Filename:     "file",
					ContentType:  "content-type",
					ContentSize:  1,
					Metadata:     map[string]string{"testkey": "testvalue"},
					StorageClass: "storage-class",
				},
				times: 1,
			},
		},
		{
			name: "should be failed when head object failed",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Bucket: &config.BucketConfig{Prefix: "/"},
					Actions: &config.ActionsConfig{
						PUT: &config.PutActionConfig{
							Config: &config.PutActionConfigConfig{
								AllowOverride: false,
							},
						},
					},
				},
				mountPath: "/mount",
			},
			args: args{
				inp: &PutInput{
					RequestPath: "/test",
					Filename:    "file",
					Body:        nil,
					ContentType: "content-type",
				},
			},
			s3ClientHeadObjectMockResult: s3ClientHeadObjectMockResult{
				input2: "/test/file",
				err:    errors.New("test"),
				times:  1,
			},
			responseHandlerInternalServerErrorMockResult: responseHandlerErrorsMockResult{
				input2: errors.New("test"),
				times:  1,
			},
		},
		{
			name: "should be failed when head object result that file exists",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Bucket: &config.BucketConfig{Prefix: "/"},
					Actions: &config.ActionsConfig{
						PUT: &config.PutActionConfig{
							Config: &config.PutActionConfigConfig{
								AllowOverride: false,
							},
						},
					},
				},
				mountPath: "/mount",
			},
			args: args{
				inp: &PutInput{
					RequestPath: "/test",
					Filename:    "file",
					Body:        nil,
					ContentType: "content-type",
				},
			},
			responseHandlerForbiddenErrorMockResult: responseHandlerErrorsMockResult{
				input2: errors.New("file detected on path /test/file for PUT request and override isn't allowed"),
				times:  1,
			},
			s3ClientHeadObjectMockResult: s3ClientHeadObjectMockResult{
				input2: "/test/file",
				res:    &s3client.HeadOutput{Key: "/test/file"},
				times:  1,
			},
		},
		{
			name: "should be ok when head object return that file doesn't exist",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name:   "name",
					Bucket: &config.BucketConfig{Prefix: "/"},
					Actions: &config.ActionsConfig{
						PUT: &config.PutActionConfig{
							Config: &config.PutActionConfigConfig{
								AllowOverride: false,
							},
						},
					},
				},
				mountPath: "/mount",
			},
			args: args{
				inp: &PutInput{
					RequestPath: "/test",
					Filename:    "file",
					Body:        nil,
					ContentType: "content-type",
				},
			},
			s3ClientHeadObjectMockResult: s3ClientHeadObjectMockResult{
				input2: "/test/file",
				res:    nil,
				times:  1,
			},
			s3ClientPutObjectMockResult: s3ClientPutObjectMockResult{
				input2: &s3client.PutInput{
					Key:         "/test/file",
					ContentType: "content-type",
				},
				res: &s3client.ResultInfo{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			webhookManagerManagePutHooksMockResult: webhookManagerManagePutHooksMockResult{
				input2: "name",
				input3: "/test",
				input4: &webhook.PutInputMetadata{
					Filename:    "file",
					ContentType: "content-type",
				},
				input5: &webhook.S3Metadata{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			s3clManagerClientForTargetMockInput: "name",
			responseHandlerPutMockResultTimes: responseHandlerPutMockResult{
				input: &responsehandlermodels.PutInput{
					Key:         "/test/file",
					Filename:    "file",
					ContentType: "content-type",
				},
				times: 1,
			},
		},
		{
			name: "should be ok with allow override and key rewrite",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name:   "name",
					Bucket: &config.BucketConfig{Prefix: "/"},
					KeyRewriteList: []*config.TargetKeyRewriteConfig{{
						SourceRegex: regexp.MustCompile("/test/file"),
						Target:      "/test1/test2/file",
						TargetType:  config.RegexTargetKeyRewriteTargetType,
					}},
					Actions: &config.ActionsConfig{
						PUT: &config.PutActionConfig{
							Config: &config.PutActionConfigConfig{
								Metadata: map[string]string{
									"testkey": "testvalue",
								},
								StorageClass:  "storage-class",
								AllowOverride: true,
							},
						},
					},
				},
				mountPath: "/mount",
			},
			args: args{
				inp: &PutInput{
					RequestPath: "/test",
					Filename:    "file",
					Body:        nil,
					ContentType: "content-type",
				},
			},
			s3ClientHeadObjectMockResult: s3ClientHeadObjectMockResult{
				times: 0,
			},
			s3ClientPutObjectMockResult: s3ClientPutObjectMockResult{
				input2: &s3client.PutInput{
					Key:         "/test1/test2/file",
					ContentType: "content-type",
					Metadata: map[string]string{
						"testkey": "testvalue",
					},
					StorageClass: "storage-class",
				},
				res: &s3client.ResultInfo{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			webhookManagerManagePutHooksMockResult: webhookManagerManagePutHooksMockResult{
				input2: "name",
				input3: "/test",
				input4: &webhook.PutInputMetadata{
					Filename:    "file",
					ContentType: "content-type",
				},
				input5: &webhook.S3Metadata{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			s3clManagerClientForTargetMockInput: "name",
			responseHandlerPutMockResultTimes: responseHandlerPutMockResult{
				input: &responsehandlermodels.PutInput{
					Key:          "/test1/test2/file",
					Filename:     "file",
					ContentType:  "content-type",
					Metadata:     map[string]string{"testkey": "testvalue"},
					StorageClass: "storage-class",
				},
				times: 1,
			},
		},
		{
			name: "should be ok to do templating on metadata",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name:   "name",
					Bucket: &config.BucketConfig{Prefix: "/"},
					Actions: &config.ActionsConfig{
						PUT: &config.PutActionConfig{
							Config: &config.PutActionConfigConfig{
								Metadata: map[string]string{
									"fixed":   "fixed",
									"testkey": "{{ .Key }}",
									"tpl":     "{{ .Key }} - {{ .Input.ContentType }}",
								},
								StorageClass:  "storage-class",
								AllowOverride: true,
							},
						},
					},
				},
				mountPath: "/mount",
			},
			args: args{
				inp: &PutInput{
					RequestPath: "/test",
					Filename:    "file",
					Body:        nil,
					ContentType: "content-type",
				},
			},
			s3ClientHeadObjectMockResult: s3ClientHeadObjectMockResult{
				times: 0,
			},
			s3ClientPutObjectMockResult: s3ClientPutObjectMockResult{
				input2: &s3client.PutInput{
					Key:         "/test/file",
					ContentType: "content-type",
					Metadata: map[string]string{
						"fixed":   "fixed",
						"testkey": "/test/file",
						"tpl":     "/test/file - content-type",
					},
					StorageClass: "storage-class",
				},
				res: &s3client.ResultInfo{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			webhookManagerManagePutHooksMockResult: webhookManagerManagePutHooksMockResult{
				input2: "name",
				input3: "/test",
				input4: &webhook.PutInputMetadata{
					Filename:    "file",
					ContentType: "content-type",
				},
				input5: &webhook.S3Metadata{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			s3clManagerClientForTargetMockInput: "name",
			responseHandlerPutMockResultTimes: responseHandlerPutMockResult{
				input: &responsehandlermodels.PutInput{
					Key:         "/test/file",
					Filename:    "file",
					ContentType: "content-type",
					Metadata: map[string]string{
						"fixed":   "fixed",
						"testkey": "/test/file",
						"tpl":     "/test/file - content-type",
					},
					StorageClass: "storage-class",
				},
				times: 1,
			},
		},
		{
			name: "should be ok to flush empty metadata",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name:   "name",
					Bucket: &config.BucketConfig{Prefix: "/"},
					Actions: &config.ActionsConfig{
						PUT: &config.PutActionConfig{
							Config: &config.PutActionConfigConfig{
								Metadata: map[string]string{
									"fixed":   "fixed",
									"testkey": "",
								},
								StorageClass:  "storage-class",
								AllowOverride: true,
							},
						},
					},
				},
				mountPath: "/mount",
			},
			args: args{
				inp: &PutInput{
					RequestPath: "/test",
					Filename:    "file",
					Body:        nil,
					ContentType: "content-type",
				},
			},
			s3ClientHeadObjectMockResult: s3ClientHeadObjectMockResult{
				times: 0,
			},
			s3ClientPutObjectMockResult: s3ClientPutObjectMockResult{
				input2: &s3client.PutInput{
					Key:         "/test/file",
					ContentType: "content-type",
					Metadata: map[string]string{
						"fixed": "fixed",
					},
					StorageClass: "storage-class",
				},
				res: &s3client.ResultInfo{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			webhookManagerManagePutHooksMockResult: webhookManagerManagePutHooksMockResult{
				input2: "name",
				input3: "/test",
				input4: &webhook.PutInputMetadata{
					Filename:    "file",
					ContentType: "content-type",
				},
				input5: &webhook.S3Metadata{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			s3clManagerClientForTargetMockInput: "name",
			responseHandlerPutMockResultTimes: responseHandlerPutMockResult{
				input: &responsehandlermodels.PutInput{
					Key:         "/test/file",
					Filename:    "file",
					ContentType: "content-type",
					Metadata: map[string]string{
						"fixed": "fixed",
					},
					StorageClass: "storage-class",
				},
				times: 1,
			},
		},
		{
			name: "should be ok to do templating on metadata and remove new lines",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name:   "name",
					Bucket: &config.BucketConfig{Prefix: "/"},
					Actions: &config.ActionsConfig{
						PUT: &config.PutActionConfig{
							Config: &config.PutActionConfigConfig{
								Metadata: map[string]string{
									"fixed":   "fixed",
									"testkey": "{{ .Key }}",
									"tpl": `
{{ .Key }} - {{ .Input.ContentType }}
`,
								},
								StorageClass:  "storage-class",
								AllowOverride: true,
							},
						},
					},
				},
				mountPath: "/mount",
			},
			args: args{
				inp: &PutInput{
					RequestPath: "/test",
					Filename:    "file",
					Body:        nil,
					ContentType: "content-type",
				},
			},
			s3ClientHeadObjectMockResult: s3ClientHeadObjectMockResult{
				times: 0,
			},
			s3ClientPutObjectMockResult: s3ClientPutObjectMockResult{
				input2: &s3client.PutInput{
					Key:         "/test/file",
					ContentType: "content-type",
					Metadata: map[string]string{
						"fixed":   "fixed",
						"testkey": "/test/file",
						"tpl":     "/test/file - content-type",
					},
					StorageClass: "storage-class",
				},
				res: &s3client.ResultInfo{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			webhookManagerManagePutHooksMockResult: webhookManagerManagePutHooksMockResult{
				input2: "name",
				input3: "/test",
				input4: &webhook.PutInputMetadata{
					Filename:    "file",
					ContentType: "content-type",
				},
				input5: &webhook.S3Metadata{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			s3clManagerClientForTargetMockInput: "name",
			responseHandlerPutMockResultTimes: responseHandlerPutMockResult{
				input: &responsehandlermodels.PutInput{
					Key:         "/test/file",
					Filename:    "file",
					ContentType: "content-type",
					Metadata: map[string]string{
						"fixed":   "fixed",
						"testkey": "/test/file",
						"tpl":     "/test/file - content-type",
					},
					StorageClass: "storage-class",
				},
				times: 1,
			},
		},
		{
			name: "should be ok to do templating on storage class",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name:   "name",
					Bucket: &config.BucketConfig{Prefix: "/"},
					Actions: &config.ActionsConfig{
						PUT: &config.PutActionConfig{
							Config: &config.PutActionConfigConfig{
								Metadata: map[string]string{
									"fixed": "fixed",
								},
								StorageClass:  "{{ .Key }} - {{ .Input.ContentType }}",
								AllowOverride: true,
							},
						},
					},
				},
				mountPath: "/mount",
			},
			args: args{
				inp: &PutInput{
					RequestPath: "/test",
					Filename:    "file",
					Body:        nil,
					ContentType: "content-type",
				},
			},
			s3ClientHeadObjectMockResult: s3ClientHeadObjectMockResult{
				times: 0,
			},
			s3ClientPutObjectMockResult: s3ClientPutObjectMockResult{
				input2: &s3client.PutInput{
					Key:         "/test/file",
					ContentType: "content-type",
					Metadata: map[string]string{
						"fixed": "fixed",
					},
					StorageClass: "/test/file - content-type",
				},
				res: &s3client.ResultInfo{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			webhookManagerManagePutHooksMockResult: webhookManagerManagePutHooksMockResult{
				input2: "name",
				input3: "/test",
				input4: &webhook.PutInputMetadata{
					Filename:    "file",
					ContentType: "content-type",
				},
				input5: &webhook.S3Metadata{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			s3clManagerClientForTargetMockInput: "name",
			responseHandlerPutMockResultTimes: responseHandlerPutMockResult{
				input: &responsehandlermodels.PutInput{
					Key:         "/test/file",
					Filename:    "file",
					ContentType: "content-type",
					Metadata: map[string]string{
						"fixed": "fixed",
					},
					StorageClass: "/test/file - content-type",
				},
				times: 1,
			},
		},
		{
			name: "should be ok to flush storage class",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name:   "name",
					Bucket: &config.BucketConfig{Prefix: "/"},
					Actions: &config.ActionsConfig{
						PUT: &config.PutActionConfig{
							Config: &config.PutActionConfigConfig{
								Metadata: map[string]string{
									"fixed": "fixed",
								},
								StorageClass:  "",
								AllowOverride: true,
							},
						},
					},
				},
				mountPath: "/mount",
			},
			args: args{
				inp: &PutInput{
					RequestPath: "/test",
					Filename:    "file",
					Body:        nil,
					ContentType: "content-type",
				},
			},
			s3ClientHeadObjectMockResult: s3ClientHeadObjectMockResult{
				times: 0,
			},
			s3ClientPutObjectMockResult: s3ClientPutObjectMockResult{
				input2: &s3client.PutInput{
					Key:         "/test/file",
					ContentType: "content-type",
					Metadata: map[string]string{
						"fixed": "fixed",
					},
					StorageClass: "",
				},
				res: &s3client.ResultInfo{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			webhookManagerManagePutHooksMockResult: webhookManagerManagePutHooksMockResult{
				input2: "name",
				input3: "/test",
				input4: &webhook.PutInputMetadata{
					Filename:    "file",
					ContentType: "content-type",
				},
				input5: &webhook.S3Metadata{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			s3clManagerClientForTargetMockInput: "name",
			responseHandlerPutMockResultTimes: responseHandlerPutMockResult{
				input: &responsehandlermodels.PutInput{
					Key:         "/test/file",
					Filename:    "file",
					ContentType: "content-type",
					Metadata: map[string]string{
						"fixed": "fixed",
					},
				},
				times: 1,
			},
		},
		{
			name: "should be ok to do templating on storage class and remove new lines",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name:   "name",
					Bucket: &config.BucketConfig{Prefix: "/"},
					Actions: &config.ActionsConfig{
						PUT: &config.PutActionConfig{
							Config: &config.PutActionConfigConfig{
								Metadata: map[string]string{
									"fixed": "fixed",
								},
								StorageClass: `
{{ .Key }} - {{ .Input.ContentType }}
`,
								AllowOverride: true,
							},
						},
					},
				},
				mountPath: "/mount",
			},
			args: args{
				inp: &PutInput{
					RequestPath: "/test",
					Filename:    "file",
					Body:        nil,
					ContentType: "content-type",
				},
			},
			s3ClientHeadObjectMockResult: s3ClientHeadObjectMockResult{
				times: 0,
			},
			s3ClientPutObjectMockResult: s3ClientPutObjectMockResult{
				input2: &s3client.PutInput{
					Key:         "/test/file",
					ContentType: "content-type",
					Metadata: map[string]string{
						"fixed": "fixed",
					},
					StorageClass: "/test/file - content-type",
				},
				res: &s3client.ResultInfo{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			webhookManagerManagePutHooksMockResult: webhookManagerManagePutHooksMockResult{
				input2: "name",
				input3: "/test",
				input4: &webhook.PutInputMetadata{
					Filename:    "file",
					ContentType: "content-type",
				},
				input5: &webhook.S3Metadata{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			s3clManagerClientForTargetMockInput: "name",
			responseHandlerPutMockResultTimes: responseHandlerPutMockResult{
				input: &responsehandlermodels.PutInput{
					Key:         "/test/file",
					Filename:    "file",
					ContentType: "content-type",
					Metadata: map[string]string{
						"fixed": "fixed",
					},
					StorageClass: "/test/file - content-type",
				},
				times: 1,
			},
		},
		{
			name: "should be ok to do templating on metadata using request headers",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name:   "name",
					Bucket: &config.BucketConfig{Prefix: "/"},
					Actions: &config.ActionsConfig{
						PUT: &config.PutActionConfig{
							Config: &config.PutActionConfigConfig{
								Metadata: map[string]string{
									"first-header-value-only-key": `{{ .Input.RequestHeaders.Get "X-Custom-Header" }}`,
									"all-header-values-key":       `{{ join "," (index .Input.RequestHeaders "X-Custom-Header") }}`,
									"header-normalised-test-key":  `{{ .Input.RequestHeaders.Get "x-CASE-is-NORMALISED" }}`,
								},
								AllowOverride: true,
							},
						},
					},
				},
				mountPath: "/mount",
			},
			args: args{
				inp: &PutInput{
					RequestPath: "/test",
					Filename:    "file",
					Body:        nil,
					ContentType: "content-type",
					RequestHeaders: func() http.Header {
						h := http.Header{}
						h["X-Custom-Header"] = []string{"first-value", "second-value"}
						h["X-Case-Is-Normalised"] = []string{"test-value"}
						return h
					}(),
				},
			},
			s3ClientHeadObjectMockResult: s3ClientHeadObjectMockResult{
				times: 0,
			},
			s3ClientPutObjectMockResult: s3ClientPutObjectMockResult{
				input2: &s3client.PutInput{
					Key:         "/test/file",
					ContentType: "content-type",
					Metadata: map[string]string{
						"first-header-value-only-key": "first-value",
						"all-header-values-key":       "first-value,second-value",
						"header-normalised-test-key":  "test-value",
					},
				},
				res: &s3client.ResultInfo{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			webhookManagerManagePutHooksMockResult: webhookManagerManagePutHooksMockResult{
				input2: "name",
				input3: "/test",
				input4: &webhook.PutInputMetadata{
					Filename:    "file",
					ContentType: "content-type",
				},
				input5: &webhook.S3Metadata{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			s3clManagerClientForTargetMockInput: "name",
			responseHandlerPutMockResultTimes: responseHandlerPutMockResult{
				input: &responsehandlermodels.PutInput{
					Key:         "/test/file",
					Filename:    "file",
					ContentType: "content-type",
					Metadata: map[string]string{
						"first-header-value-only-key": "first-value",
						"all-header-values-key":       "first-value,second-value",
						"header-normalised-test-key":  "test-value",
					},
				},
				times: 1,
			},
		},
		{
			name: "should be ok to do templating on system metadata using request headers",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name:   "name",
					Bucket: &config.BucketConfig{Prefix: "/"},
					Actions: &config.ActionsConfig{
						PUT: &config.PutActionConfig{
							Config: &config.PutActionConfigConfig{
								SystemMetadata: &config.PutActionConfigSystemMetadataConfig{
									ContentLanguage:    `{{ .Input.RequestHeaders.Get "Content-Language" }}`,
									ContentDisposition: `{{ .Input.RequestHeaders.Get "X-Content-Disposition" }}`,
								},
								AllowOverride: true,
							},
						},
					},
				},
				mountPath: "/mount",
			},
			args: args{
				inp: &PutInput{
					RequestPath: "/test",
					Filename:    "file",
					Body:        nil,
					ContentType: "content-type",
					RequestHeaders: func() http.Header {
						h := http.Header{}
						h["Content-Language"] = []string{"en-US"}
						h["X-Content-Disposition"] = []string{`attachment; filename="file.txt"`}
						return h
					}(),
				},
			},
			s3ClientHeadObjectMockResult: s3ClientHeadObjectMockResult{
				times: 0,
			},
			s3ClientPutObjectMockResult: s3ClientPutObjectMockResult{
				input2: &s3client.PutInput{
					Key:                "/test/file",
					ContentType:        "content-type",
					ContentLanguage:    "en-US",
					ContentDisposition: `attachment; filename="file.txt"`,
				},
				res: &s3client.ResultInfo{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			webhookManagerManagePutHooksMockResult: webhookManagerManagePutHooksMockResult{
				input2: "name",
				input3: "/test",
				input4: &webhook.PutInputMetadata{
					Filename:    "file",
					ContentType: "content-type",
				},
				input5: &webhook.S3Metadata{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			s3clManagerClientForTargetMockInput: "name",
			responseHandlerPutMockResultTimes: responseHandlerPutMockResult{
				input: &responsehandlermodels.PutInput{
					Key:         "/test/file",
					Filename:    "file",
					ContentType: "content-type",
				},
				times: 1,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create go mock controller
			ctrl := gomock.NewController(t)

			// Create mocks
			resHandlerMock := responsehandlermocks.NewMockResponseHandler(ctrl)
			s3ClientMock := s3clientmocks.NewMockClient(ctrl)
			s3clManagerMock := s3clientmocks.NewMockManager(ctrl)
			webhookManagerMock := wmocks.NewMockManager(ctrl)

			// Create context
			ctx := context.TODO()

			// Add response handler to context
			ctx = responsehandler.SetResponseHandlerInContext(ctx, resHandlerMock)

			// Add logger to context
			ctx = log.SetLoggerInContext(ctx, log.NewLogger())

			resHandlerMock.EXPECT().
				InternalServerError(gomock.Any(), tt.responseHandlerInternalServerErrorMockResult.input2).
				Times(tt.responseHandlerInternalServerErrorMockResult.times)
			resHandlerMock.EXPECT().
				ForbiddenError(gomock.Any(), tt.responseHandlerForbiddenErrorMockResult.input2).
				Times(tt.responseHandlerForbiddenErrorMockResult.times)
			resHandlerMock.EXPECT().Put(
				gomock.Any(),
				tt.responseHandlerPutMockResultTimes.input,
			).Times(tt.responseHandlerPutMockResultTimes.times)

			s3ClientMock.EXPECT().
				HeadObject(ctx, tt.s3ClientHeadObjectMockResult.input2).
				Return(
					tt.s3ClientHeadObjectMockResult.res,
					nil,
					tt.s3ClientHeadObjectMockResult.err,
				).
				Times(tt.s3ClientHeadObjectMockResult.times)
			s3ClientMock.EXPECT().
				PutObject(ctx, tt.s3ClientPutObjectMockResult.input2).
				Return(
					tt.s3ClientPutObjectMockResult.res,
					tt.s3ClientPutObjectMockResult.err,
				).
				Times(tt.s3ClientPutObjectMockResult.times)

			s3clManagerMock.EXPECT().
				GetClientForTarget(tt.s3clManagerClientForTargetMockInput).
				AnyTimes().
				Return(s3ClientMock)

			webhookManagerMock.EXPECT().
				ManagePUTHooks(
					ctx,
					tt.webhookManagerManagePutHooksMockResult.input2,
					tt.webhookManagerManagePutHooksMockResult.input3,
					tt.webhookManagerManagePutHooksMockResult.input4,
					tt.webhookManagerManagePutHooksMockResult.input5,
				).
				Times(
					tt.webhookManagerManagePutHooksMockResult.times,
				)

			rctx := &bucketReqImpl{
				s3ClientManager: s3clManagerMock,
				webhookManager:  webhookManagerMock,
				targetCfg:       tt.fields.targetCfg,
				mountPath:       tt.fields.mountPath,
			}
			rctx.Put(ctx, tt.args.inp)
		})
	}
}

func Test_requestContext_Get(t *testing.T) {
	fakeDate := time.Date(1990, time.December, 25, 1, 1, 1, 1, time.UTC)
	body := io.NopCloser(strings.NewReader("Hello"))

	type responseHandlerErrorsMockResult struct {
		input2 error
		times  int
	}
	type responseHandlerStreamFileMockResult struct {
		input *responsehandlermodels.StreamInput
		err   error
		times int
	}
	type responseHandlerFoldersFilesListMockResult struct {
		input2 []*responsehandlermodels.Entry
		times  int
	}
	type s3ClientListFilesAndDirectoriesMockResult struct {
		input2 string
		res    []*s3client.ListElementOutput
		res2   *s3client.ResultInfo
		err    error
		times  int
	}
	type s3ClientHeadObjectMockResult struct {
		input2 string
		err    error
		res    *s3client.HeadOutput
		times  int
	}
	type s3ClientGetObjectMockResult struct {
		input2 *s3client.GetInput
		res    *s3client.GetOutput
		res2   *s3client.ResultInfo
		err    error
		times  int
	}
	type webhookManagerManageGetHooksMockResult struct {
		input2 string
		input3 string
		input4 *webhook.GetInputMetadata
		input5 *webhook.S3Metadata
		times  int
	}
	type fields struct {
		targetCfg *config.TargetConfig
		mountPath string
	}
	type args struct {
		input *GetInput
	}
	tests := []struct {
		name                                         string
		fields                                       fields
		args                                         args
		responseHandlerInternalServerErrorMockResult responseHandlerErrorsMockResult
		responseHandlerForbiddenErrorMockResult      responseHandlerErrorsMockResult
		responseHandlerNotFoundErrorMockResult       responseHandlerErrorsMockResult
		responseHandlerStreamFileMockResult          responseHandlerStreamFileMockResult
		responseHandlerFoldersFilesListMockResult    responseHandlerFoldersFilesListMockResult
		responseHandlerNotModifiedTimes              int
		responseHandlerPreconditionFailedTimes       int
		s3ClientHeadObjectMockResult                 s3ClientHeadObjectMockResult
		s3ClientListFilesAndDirectoriesMockResult    s3ClientListFilesAndDirectoriesMockResult
		s3ClientGetObjectMockResult                  s3ClientGetObjectMockResult
		s3clManagerClientForTargetMockInput          string
		webhookManagerManageGetHooksMockResult       webhookManagerManageGetHooksMockResult
	}{
		{
			name: "should fail if list files and directories failed",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name: "target",
					Bucket: &config.BucketConfig{
						Name:   "bucket1",
						Prefix: "/",
					},
					Actions: &config.ActionsConfig{GET: &config.GetActionConfig{}},
				},
				mountPath: "/mount",
			},
			args: args{
				input: &GetInput{RequestPath: "/folder/"},
			},
			s3clManagerClientForTargetMockInput: "target",
			s3ClientListFilesAndDirectoriesMockResult: s3ClientListFilesAndDirectoriesMockResult{
				input2: "/folder/",
				err:    errors.New("test"),
				times:  1,
			},
			responseHandlerInternalServerErrorMockResult: responseHandlerErrorsMockResult{
				input2: errors.New("test"),
				times:  1,
			},
		},
		{
			name: "should be ok to list files and directories",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name: "target",
					Bucket: &config.BucketConfig{
						Name:   "bucket1",
						Prefix: "/",
					},
					Actions: &config.ActionsConfig{GET: &config.GetActionConfig{}},
				},
				mountPath: "/mount",
			},
			args: args{
				input: &GetInput{
					RequestPath:       "/folder/",
					IfModifiedSince:   &fakeDate,
					IfMatch:           "ifmatch",
					IfNoneMatch:       "ifnonematch",
					IfUnmodifiedSince: &fakeDate,
					Range:             "range",
				},
			},
			s3clManagerClientForTargetMockInput: "target",
			s3ClientListFilesAndDirectoriesMockResult: s3ClientListFilesAndDirectoriesMockResult{
				input2: "/folder/",
				res: []*s3client.ListElementOutput{
					{
						Name:         "file1",
						Type:         "FILE",
						ETag:         "etag",
						LastModified: fakeDate,
						Size:         300,
						Key:          "/folder/file1",
					},
				},
				res2: &s3client.ResultInfo{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			webhookManagerManageGetHooksMockResult: webhookManagerManageGetHooksMockResult{
				input2: "target",
				input3: "/folder/",
				input4: &webhook.GetInputMetadata{
					IfModifiedSince:   &fakeDate,
					IfMatch:           "ifmatch",
					IfNoneMatch:       "ifnonematch",
					IfUnmodifiedSince: &fakeDate,
					Range:             "range",
				},
				input5: &webhook.S3Metadata{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			responseHandlerFoldersFilesListMockResult: responseHandlerFoldersFilesListMockResult{
				input2: []*responsehandlermodels.Entry{{
					Type:         "FILE",
					ETag:         "etag",
					LastModified: fakeDate,
					Name:         "file1",
					Size:         300,
					Key:          "/folder/file1",
					Path:         "/mount/folder/file1",
				}},
				times: 1,
			},
		},
		{
			name: "should be ok to find and load index document",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name: "target",
					Bucket: &config.BucketConfig{
						Name:   "bucket1",
						Prefix: "/",
					},
					Actions: &config.ActionsConfig{GET: &config.GetActionConfig{
						Config: &config.GetActionConfigConfig{IndexDocument: "index.html"},
					}},
				},
				mountPath: "/mount",
			},
			args: args{
				input: &GetInput{RequestPath: "/folder/"},
			},
			s3clManagerClientForTargetMockInput: "target",
			s3ClientHeadObjectMockResult: s3ClientHeadObjectMockResult{
				input2: "/folder/index.html",
				res: &s3client.HeadOutput{
					Type: "FILE",
					Key:  "/folder/index.html",
				},
				times: 1,
			},
			s3ClientGetObjectMockResult: s3ClientGetObjectMockResult{
				input2: &s3client.GetInput{
					Key: "/folder/index.html",
				},
				res: &s3client.GetOutput{
					Body: body,
					BaseFileOutput: &s3client.BaseFileOutput{
						ContentType: "text/html; charset=utf-8",
					},
				},
				res2: &s3client.ResultInfo{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			webhookManagerManageGetHooksMockResult: webhookManagerManageGetHooksMockResult{
				input2: "target",
				input3: "/folder/",
				input4: &webhook.GetInputMetadata{},
				input5: &webhook.S3Metadata{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			responseHandlerStreamFileMockResult: responseHandlerStreamFileMockResult{
				input: &responsehandlermodels.StreamInput{
					Body:        body,
					ContentType: "text/html; charset=utf-8",
				},
				times: 1,
			},
		},
		{
			name: "should return a 304 when S3 client return a 304 error",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name: "target",
					Bucket: &config.BucketConfig{
						Name:   "bucket1",
						Prefix: "/",
					},
					Actions: &config.ActionsConfig{GET: &config.GetActionConfig{
						Config: &config.GetActionConfigConfig{IndexDocument: "index.html"},
					}},
				},
				mountPath: "/mount",
			},
			args: args{
				input: &GetInput{RequestPath: "/folder/"},
			},
			s3clManagerClientForTargetMockInput: "target",
			s3ClientHeadObjectMockResult: s3ClientHeadObjectMockResult{
				input2: "/folder/index.html",
				res: &s3client.HeadOutput{
					Type: "FILE",
					Key:  "/folder/index.html",
				},
				times: 1,
			},
			s3ClientGetObjectMockResult: s3ClientGetObjectMockResult{
				input2: &s3client.GetInput{
					Key: "/folder/index.html",
				},
				res2: &s3client.ResultInfo{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				err:   s3client.ErrNotModified,
				times: 1,
			},
			responseHandlerNotModifiedTimes: 1,
		},
		{
			name: "should return a 412 when S3 client return a 412 error",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name: "target",
					Bucket: &config.BucketConfig{
						Name:   "bucket1",
						Prefix: "/",
					},
					Actions: &config.ActionsConfig{GET: &config.GetActionConfig{
						Config: &config.GetActionConfigConfig{IndexDocument: "index.html"},
					}},
				},
				mountPath: "/mount",
			},
			args: args{
				input: &GetInput{RequestPath: "/folder/"},
			},
			s3clManagerClientForTargetMockInput: "target",
			s3ClientHeadObjectMockResult: s3ClientHeadObjectMockResult{
				input2: "/folder/index.html",
				res: &s3client.HeadOutput{
					Type: "FILE",
					Key:  "/folder/index.html",
				},
				times: 1,
			},
			s3ClientGetObjectMockResult: s3ClientGetObjectMockResult{
				input2: &s3client.GetInput{
					Key: "/folder/index.html",
				},
				res2: &s3client.ResultInfo{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				err:   s3client.ErrPreconditionFailed,
				times: 1,
			},
			responseHandlerPreconditionFailedTimes: 1,
		},
		{
			name: "should be ok to not find index document when index document is enabled",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name: "target",
					Bucket: &config.BucketConfig{
						Name:   "bucket1",
						Prefix: "/",
					},
					Actions: &config.ActionsConfig{GET: &config.GetActionConfig{
						Config: &config.GetActionConfigConfig{IndexDocument: "index.html"},
					}},
				},
				mountPath: "/mount",
			},
			args: args{
				input: &GetInput{RequestPath: "/folder/"},
			},
			s3clManagerClientForTargetMockInput: "target",
			s3ClientListFilesAndDirectoriesMockResult: s3ClientListFilesAndDirectoriesMockResult{
				input2: "/folder/",
				res: []*s3client.ListElementOutput{
					{
						Name:         "file1",
						Type:         "FILE",
						ETag:         "etag",
						LastModified: fakeDate,
						Size:         300,
						Key:          "/folder/file1",
					},
				},
				res2: &s3client.ResultInfo{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			webhookManagerManageGetHooksMockResult: webhookManagerManageGetHooksMockResult{
				input2: "target",
				input3: "/folder/",
				input4: &webhook.GetInputMetadata{},
				input5: &webhook.S3Metadata{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			s3ClientHeadObjectMockResult: s3ClientHeadObjectMockResult{
				input2: "/folder/index.html",
				err:    s3client.ErrNotFound,
				times:  1,
			},
			responseHandlerFoldersFilesListMockResult: responseHandlerFoldersFilesListMockResult{
				input2: []*responsehandlermodels.Entry{{
					Type:         "FILE",
					ETag:         "etag",
					LastModified: fakeDate,
					Name:         "file1",
					Size:         300,
					Key:          "/folder/file1",
					Path:         "/mount/folder/file1",
				}},
				times: 1,
			},
		},
		{
			name: "should fail to find and load index document with unknown error on head file",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name: "target",
					Bucket: &config.BucketConfig{
						Name:   "bucket1",
						Prefix: "/",
					},
					Actions: &config.ActionsConfig{GET: &config.GetActionConfig{
						Config: &config.GetActionConfigConfig{IndexDocument: "index.html"},
					}},
				},
				mountPath: "/mount",
			},
			args: args{
				input: &GetInput{RequestPath: "/folder/"},
			},
			s3clManagerClientForTargetMockInput: "target",
			s3ClientHeadObjectMockResult: s3ClientHeadObjectMockResult{
				input2: "/folder/index.html",
				err:    errors.New("error"),
				times:  1,
			},
			responseHandlerInternalServerErrorMockResult: responseHandlerErrorsMockResult{
				input2: errors.New("error"),
				times:  1,
			},
		},
		{
			name: "should fail to find and load index document with not found error on get file",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name: "target",
					Bucket: &config.BucketConfig{
						Name:   "bucket1",
						Prefix: "/",
					},
					Actions: &config.ActionsConfig{GET: &config.GetActionConfig{
						Config: &config.GetActionConfigConfig{IndexDocument: "index.html"},
					}},
				},
				mountPath: "/mount",
			},
			args: args{
				input: &GetInput{RequestPath: "/folder/"},
			},
			s3clManagerClientForTargetMockInput: "target",
			s3ClientHeadObjectMockResult: s3ClientHeadObjectMockResult{
				input2: "/folder/index.html",
				res: &s3client.HeadOutput{
					Type: "FILE",
					Key:  "/folder/index.html",
				},
				times: 1,
			},
			s3ClientGetObjectMockResult: s3ClientGetObjectMockResult{
				input2: &s3client.GetInput{
					Key: "/folder/index.html",
				},
				err:   s3client.ErrNotFound,
				times: 1,
			},
			responseHandlerNotFoundErrorMockResult: responseHandlerErrorsMockResult{
				input2: nil,
				times:  1,
			},
		},
		{
			name: "should fail to find and load index document with error on get file",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name: "target",
					Bucket: &config.BucketConfig{
						Name:   "bucket1",
						Prefix: "/",
					},
					Actions: &config.ActionsConfig{GET: &config.GetActionConfig{
						Config: &config.GetActionConfigConfig{IndexDocument: "index.html"},
					}},
				},
				mountPath: "/mount",
			},
			args: args{
				input: &GetInput{RequestPath: "/folder/"},
			},
			s3clManagerClientForTargetMockInput: "target",
			s3ClientHeadObjectMockResult: s3ClientHeadObjectMockResult{
				input2: "/folder/index.html",
				res: &s3client.HeadOutput{
					Type: "FILE",
					Key:  "/folder/index.html",
				},
				times: 1,
			},
			s3ClientGetObjectMockResult: s3ClientGetObjectMockResult{
				input2: &s3client.GetInput{
					Key: "/folder/index.html",
				},
				err:   errors.New("test-error"),
				times: 1,
			},
			responseHandlerInternalServerErrorMockResult: responseHandlerErrorsMockResult{
				input2: errors.New("test-error"),
				times:  1,
			},
		},
		{
			name: "should be ok to get file",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name: "target",
					Bucket: &config.BucketConfig{
						Name:   "bucket1",
						Prefix: "/",
					},
					Actions: &config.ActionsConfig{GET: &config.GetActionConfig{}},
				},
				mountPath: "/mount",
			},
			args: args{
				input: &GetInput{RequestPath: "/folder/index.html"},
			},
			s3clManagerClientForTargetMockInput: "target",
			s3ClientGetObjectMockResult: s3ClientGetObjectMockResult{
				input2: &s3client.GetInput{
					Key: "/folder/index.html",
				},
				res: &s3client.GetOutput{
					Body: body,
					BaseFileOutput: &s3client.BaseFileOutput{
						ContentDisposition: "disposition",
						ContentType:        "type",
					},
				},
				res2: &s3client.ResultInfo{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			webhookManagerManageGetHooksMockResult: webhookManagerManageGetHooksMockResult{
				input2: "target",
				input3: "/folder/index.html",
				input4: &webhook.GetInputMetadata{},
				input5: &webhook.S3Metadata{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			responseHandlerStreamFileMockResult: responseHandlerStreamFileMockResult{
				input: &responsehandlermodels.StreamInput{
					Body:               body,
					ContentDisposition: "disposition",
					ContentType:        "type",
				},
				times: 1,
			},
		},
		{
			name: "should return a 304 error when S3 return a 304 error",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name: "target",
					Bucket: &config.BucketConfig{
						Name:   "bucket1",
						Prefix: "/",
					},
					Actions: &config.ActionsConfig{GET: &config.GetActionConfig{}},
				},
				mountPath: "/mount",
			},
			args: args{
				input: &GetInput{RequestPath: "/folder/index.html"},
			},
			s3clManagerClientForTargetMockInput: "target",
			s3ClientGetObjectMockResult: s3ClientGetObjectMockResult{
				input2: &s3client.GetInput{
					Key: "/folder/index.html",
				},
				err:   s3client.ErrNotModified,
				times: 1,
			},
			responseHandlerNotModifiedTimes: 1,
		},
		{
			name: "should return a 412 error when S3 return a 412 error",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name: "target",
					Bucket: &config.BucketConfig{
						Name:   "bucket1",
						Prefix: "/",
					},
					Actions: &config.ActionsConfig{GET: &config.GetActionConfig{}},
				},
				mountPath: "/mount",
			},
			args: args{
				input: &GetInput{RequestPath: "/folder/index.html"},
			},
			s3clManagerClientForTargetMockInput: "target",
			s3ClientGetObjectMockResult: s3ClientGetObjectMockResult{
				input2: &s3client.GetInput{
					Key: "/folder/index.html",
				},
				err:   s3client.ErrPreconditionFailed,
				times: 1,
			},
			responseHandlerPreconditionFailedTimes: 1,
		},
		{
			name: "should fail to get file when not found error is raised",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name: "target",
					Bucket: &config.BucketConfig{
						Name:   "bucket1",
						Prefix: "/",
					},
					Actions: &config.ActionsConfig{GET: &config.GetActionConfig{}},
				},
				mountPath: "/mount",
			},
			args: args{
				input: &GetInput{RequestPath: "/folder/index.html"},
			},
			s3clManagerClientForTargetMockInput: "target",
			s3ClientGetObjectMockResult: s3ClientGetObjectMockResult{
				input2: &s3client.GetInput{
					Key: "/folder/index.html",
				},
				err:   s3client.ErrNotFound,
				times: 1,
			},
			responseHandlerNotFoundErrorMockResult: responseHandlerErrorsMockResult{
				times: 1,
			},
		},
		{
			name: "should fail to get file when error is raised",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name: "target",
					Bucket: &config.BucketConfig{
						Name:   "bucket1",
						Prefix: "/",
					},
				},
				mountPath: "/mount",
			},
			args: args{
				input: &GetInput{RequestPath: "/folder/index.html"},
			},
			s3clManagerClientForTargetMockInput: "target",
			s3ClientGetObjectMockResult: s3ClientGetObjectMockResult{
				input2: &s3client.GetInput{
					Key: "/folder/index.html",
				},
				err:   errors.New("test-error"),
				times: 1,
			},
			responseHandlerInternalServerErrorMockResult: responseHandlerErrorsMockResult{
				input2: errors.New("test-error"),
				times:  1,
			},
		},
		{
			name: "should be ok to get file with key rewrite",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name: "target",
					Bucket: &config.BucketConfig{
						Name:   "bucket1",
						Prefix: "/",
					},
					KeyRewriteList: []*config.TargetKeyRewriteConfig{{
						SourceRegex: regexp.MustCompile(`^/folder/index\.html$`),
						Target:      "/fake/fake.html",
						TargetType:  config.RegexTargetKeyRewriteTargetType,
					}},
					Actions: &config.ActionsConfig{GET: &config.GetActionConfig{}},
				},
				mountPath: "/mount",
			},
			args: args{
				input: &GetInput{RequestPath: "/folder/index.html"},
			},
			s3clManagerClientForTargetMockInput: "target",
			s3ClientGetObjectMockResult: s3ClientGetObjectMockResult{
				input2: &s3client.GetInput{
					Key: "/fake/fake.html",
				},
				res: &s3client.GetOutput{
					Body: body,
					BaseFileOutput: &s3client.BaseFileOutput{
						ContentType:     "type",
						ContentEncoding: "encoding",
					},
				},
				res2: &s3client.ResultInfo{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			webhookManagerManageGetHooksMockResult: webhookManagerManageGetHooksMockResult{
				input2: "target",
				input3: "/folder/index.html",
				input4: &webhook.GetInputMetadata{},
				input5: &webhook.S3Metadata{
					Bucket:     "bucket",
					Key:        "key",
					Region:     "region",
					S3Endpoint: "s3endpoint",
				},
				times: 1,
			},
			responseHandlerStreamFileMockResult: responseHandlerStreamFileMockResult{
				input: &responsehandlermodels.StreamInput{
					Body:            body,
					ContentEncoding: "encoding",
					ContentType:     "type",
				},
				times: 1,
			},
		},
		{
			name: "list bucket should not be done when disable listing is enabled",
			fields: fields{
				targetCfg: &config.TargetConfig{
					Name: "target",
					Bucket: &config.BucketConfig{
						Name:   "bucket1",
						Prefix: "/",
					},
					KeyRewriteList: []*config.TargetKeyRewriteConfig{{
						SourceRegex: regexp.MustCompile(`^/folder/index\.html$`),
						Target:      "/fake/fake.html",
						TargetType:  config.RegexTargetKeyRewriteTargetType,
					}},
					Actions: &config.ActionsConfig{GET: &config.GetActionConfig{
						Config: &config.GetActionConfigConfig{
							DisableListing: true,
						},
					}},
				},
				mountPath: "/mount",
			},
			args: args{
				input: &GetInput{RequestPath: "/folder/"},
			},
			s3ClientListFilesAndDirectoriesMockResult: s3ClientListFilesAndDirectoriesMockResult{
				times: 0,
			},
			responseHandlerFoldersFilesListMockResult: responseHandlerFoldersFilesListMockResult{
				times:  1,
				input2: []*responsehandlermodels.Entry{},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create go mock controller
			ctrl := gomock.NewController(t)

			// Create mocks
			resHandlerMock := responsehandlermocks.NewMockResponseHandler(ctrl)
			s3ClientMock := s3clientmocks.NewMockClient(ctrl)
			s3clManagerMock := s3clientmocks.NewMockManager(ctrl)
			webhookManagerMock := wmocks.NewMockManager(ctrl)

			// Create context
			ctx := context.TODO()

			// Add response handler to context
			ctx = responsehandler.SetResponseHandlerInContext(ctx, resHandlerMock)

			// Add logger to context
			ctx = log.SetLoggerInContext(ctx, log.NewLogger())

			resHandlerMock.EXPECT().
				InternalServerError(gomock.Any(), tt.responseHandlerInternalServerErrorMockResult.input2).
				Times(tt.responseHandlerInternalServerErrorMockResult.times)
			resHandlerMock.EXPECT().
				ForbiddenError(gomock.Any(), tt.responseHandlerForbiddenErrorMockResult.input2).
				Times(tt.responseHandlerForbiddenErrorMockResult.times)
			resHandlerMock.EXPECT().
				NotFoundError(gomock.Any()).
				Times(tt.responseHandlerNotFoundErrorMockResult.times)
			resHandlerMock.EXPECT().
				StreamFile(gomock.Any(), tt.responseHandlerStreamFileMockResult.input).
				Return(tt.responseHandlerStreamFileMockResult.err).
				Times(tt.responseHandlerStreamFileMockResult.times)
			resHandlerMock.EXPECT().
				NotModified().
				Times(tt.responseHandlerNotModifiedTimes)
			resHandlerMock.EXPECT().
				PreconditionFailed().
				Times(tt.responseHandlerPreconditionFailedTimes)
			resHandlerMock.EXPECT().
				FoldersFilesList(gomock.Any(), tt.responseHandlerFoldersFilesListMockResult.input2).
				Times(tt.responseHandlerFoldersFilesListMockResult.times)

			s3ClientMock.EXPECT().
				HeadObject(ctx, tt.s3ClientHeadObjectMockResult.input2).
				Return(
					tt.s3ClientHeadObjectMockResult.res,
					nil,
					tt.s3ClientHeadObjectMockResult.err,
				).
				Times(tt.s3ClientHeadObjectMockResult.times)
			s3ClientMock.EXPECT().
				GetObject(ctx, tt.s3ClientGetObjectMockResult.input2).
				Return(
					tt.s3ClientGetObjectMockResult.res,
					tt.s3ClientGetObjectMockResult.res2,
					tt.s3ClientGetObjectMockResult.err,
				).
				Times(tt.s3ClientGetObjectMockResult.times)
			s3ClientMock.EXPECT().
				ListFilesAndDirectories(ctx, tt.s3ClientListFilesAndDirectoriesMockResult.input2).
				Return(
					tt.s3ClientListFilesAndDirectoriesMockResult.res,
					tt.s3ClientListFilesAndDirectoriesMockResult.res2,
					tt.s3ClientListFilesAndDirectoriesMockResult.err,
				).
				Times(tt.s3ClientListFilesAndDirectoriesMockResult.times)

			s3clManagerMock.EXPECT().
				GetClientForTarget(tt.s3clManagerClientForTargetMockInput).
				AnyTimes().
				Return(s3ClientMock)

			webhookManagerMock.EXPECT().
				ManageGETHooks(
					ctx,
					tt.webhookManagerManageGetHooksMockResult.input2,
					tt.webhookManagerManageGetHooksMockResult.input3,
					tt.webhookManagerManageGetHooksMockResult.input4,
					tt.webhookManagerManageGetHooksMockResult.input5,
				).
				Times(
					tt.webhookManagerManageGetHooksMockResult.times,
				)

			rctx := &bucketReqImpl{
				s3ClientManager: s3clManagerMock,
				webhookManager:  webhookManagerMock,
				targetCfg:       tt.fields.targetCfg,
				mountPath:       tt.fields.mountPath,
			}
			rctx.Get(ctx, tt.args.input)
		})
	}
}

func Test_requestContext_manageKeyRewrite(t *testing.T) {
	reqMock := httptest.NewRequest("GET", "http://fake.com", nil)
	userMock := &models.BasicAuthUser{Username: "fake"}
	type fields struct {
		targetCfg      *config.TargetConfig
		generalHelpers []string
	}
	type responseHandlerGetRequestMockResult struct {
		times int
		res   *http.Request
	}
	type args struct {
		key string
	}
	tests := []struct {
		name                                string
		fields                              fields
		args                                args
		want                                string
		wantErr                             bool
		responseHandlerGetRequestMockResult responseHandlerGetRequestMockResult
		userMockResult                      models.GenericUser
	}{
		{
			name: "no key rewrite list",
			fields: fields{
				targetCfg: &config.TargetConfig{
					KeyRewriteList: nil,
				},
			},
			args: args{key: "/input"},
			want: "/input",
		},
		{
			name: "empty key rewrite list",
			fields: fields{
				targetCfg: &config.TargetConfig{
					KeyRewriteList: []*config.TargetKeyRewriteConfig{},
				},
			},
			args: args{key: "/input"},
			want: "/input",
		},
		{
			name: "not matching regexp",
			fields: fields{
				targetCfg: &config.TargetConfig{
					KeyRewriteList: []*config.TargetKeyRewriteConfig{{
						SourceRegex: regexp.MustCompile("^/fake$"),
						Target:      "/fake2",
						TargetType:  config.RegexTargetKeyRewriteTargetType,
					}},
				},
			},
			args: args{key: "/input"},
			want: "/input",
		},
		{
			name: "matching fixed regexp and fixed target",
			fields: fields{
				targetCfg: &config.TargetConfig{
					KeyRewriteList: []*config.TargetKeyRewriteConfig{{
						SourceRegex: regexp.MustCompile("^/input$"),
						Target:      "/fake2",
						TargetType:  config.RegexTargetKeyRewriteTargetType,
					}},
				},
			},
			args: args{key: "/input"},
			want: "/fake2",
		},
		{
			name: "matching regexp with catch and fixed target",
			fields: fields{
				targetCfg: &config.TargetConfig{
					KeyRewriteList: []*config.TargetKeyRewriteConfig{{
						SourceRegex: regexp.MustCompile(`^/(?P<one>\w+)$`),
						Target:      "/fake2",
						TargetType:  config.RegexTargetKeyRewriteTargetType,
					}},
				},
			},
			args: args{key: "/input"},
			want: "/fake2",
		},
		{
			name: "matching regexp with catch and template target",
			fields: fields{
				targetCfg: &config.TargetConfig{
					KeyRewriteList: []*config.TargetKeyRewriteConfig{{
						SourceRegex: regexp.MustCompile(`^/(?P<one>\w+)$`),
						Target:      "/$one/",
						TargetType:  config.RegexTargetKeyRewriteTargetType,
					}},
				},
			},
			args: args{key: "/input"},
			want: "/input/",
		},
		{
			name: "matching regexp with catch and template target (multiple values)",
			fields: fields{
				targetCfg: &config.TargetConfig{
					KeyRewriteList: []*config.TargetKeyRewriteConfig{{
						SourceRegex: regexp.MustCompile(`^/(?P<one>\w+)/(?P<two>\w+)/(?P<three>\w+)$`),
						Target:      "/$two/$one/$three/$one/",
						TargetType:  config.RegexTargetKeyRewriteTargetType,
					}},
				},
			},
			args: args{key: "/input1/input2/input3"},
			want: "/input2/input1/input3/input1/",
		},
		{
			name: "matching regexp with catch and template target (multiple values 2)",
			fields: fields{
				targetCfg: &config.TargetConfig{
					KeyRewriteList: []*config.TargetKeyRewriteConfig{{
						SourceRegex: regexp.MustCompile(`^/(?P<one>\w+)/(?P<two>\w+)/(?P<three>\w+)?$`),
						Target:      "/$two/$one/$three/$one/",
						TargetType:  config.RegexTargetKeyRewriteTargetType,
					}},
				},
			},
			args: args{key: "/input1/input2/"},
			want: "/input2/input1//input1/",
		},
		{
			name: "matching regexp with catch and template target (multiple values 3)",
			fields: fields{
				targetCfg: &config.TargetConfig{
					KeyRewriteList: []*config.TargetKeyRewriteConfig{{
						SourceRegex: regexp.MustCompile(`^/(?P<one>\w+)/(?P<two>\w+)/(?P<three>\w+)?$`),
						Target:      "/$two/$one/$three/$one/",
						TargetType:  config.RegexTargetKeyRewriteTargetType,
					}},
				},
			},
			args: args{key: "/input1/input2/input3"},
			want: "/input2/input1/input3/input1/",
		},
		{
			name: "matching regexp with catch and template target (multiple key rewrite items)",
			fields: fields{
				targetCfg: &config.TargetConfig{
					KeyRewriteList: []*config.TargetKeyRewriteConfig{
						{
							SourceRegex: regexp.MustCompile(`^/(?P<one>\w+)/$`),
							Target:      "/$one",
							TargetType:  config.RegexTargetKeyRewriteTargetType,
						},
						{
							SourceRegex: regexp.MustCompile(`^/(?P<one>\w+)/(?P<two>\w+)/(?P<three>\w+)?$`),
							Target:      "/$two/$one/$three/$one/",
							TargetType:  config.RegexTargetKeyRewriteTargetType,
						},
					},
				},
			},
			args: args{key: "/input1/input2/input3"},
			want: "/input2/input1/input3/input1/",
		},
		{
			name: "matching with template as target",
			fields: fields{
				targetCfg: &config.TargetConfig{
					KeyRewriteList: []*config.TargetKeyRewriteConfig{{
						SourceRegex: regexp.MustCompile("^/input.*$"),
						Target:      `{{ regexReplaceAll "/input1(/.*)" .Key (printf "/input1/%s${1}" .User.Username) }}`,
						TargetType:  config.TemplateTargetKeyRewriteTargetType,
					}},
				},
			},
			responseHandlerGetRequestMockResult: responseHandlerGetRequestMockResult{
				times: 1,
				res:   reqMock,
			},
			userMockResult: userMock,
			args:           args{key: "/input1/input2/input3"},
			want:           "/input1/fake/input2/input3",
		},
		{
			name: "matching with template as target (trim new line and spaces)",
			fields: fields{
				targetCfg: &config.TargetConfig{
					KeyRewriteList: []*config.TargetKeyRewriteConfig{{
						SourceRegex: regexp.MustCompile("^/input.*$"),
						Target: `
						{{ regexReplaceAll "/input1(/.*)" .Key (printf "/input1/%s${1}" .User.Username) }}`,
						TargetType: config.TemplateTargetKeyRewriteTargetType,
					}},
				},
			},
			responseHandlerGetRequestMockResult: responseHandlerGetRequestMockResult{
				times: 1,
				res:   reqMock,
			},
			userMockResult: userMock,
			args:           args{key: "/input1/input2/input3"},
			want:           "/input1/fake/input2/input3",
		},
		{
			name: "matching with template as target and general helpers",
			fields: fields{
				targetCfg: &config.TargetConfig{
					KeyRewriteList: []*config.TargetKeyRewriteConfig{{
						SourceRegex: regexp.MustCompile("^/input.*$"),
						Target:      `{{ template "main.userIdentifier" . }}`,
						TargetType:  config.TemplateTargetKeyRewriteTargetType,
					}},
				},
				generalHelpers: []string{"../../../templates/_helpers.tpl"},
			},
			responseHandlerGetRequestMockResult: responseHandlerGetRequestMockResult{
				times: 1,
				res:   reqMock,
			},
			userMockResult: userMock,
			args:           args{key: "/input1/input2/input3"},
			want:           "fake",
		},
		{
			name: "matching with template as target and target helpers",
			fields: fields{
				targetCfg: &config.TargetConfig{
					KeyRewriteList: []*config.TargetKeyRewriteConfig{{
						SourceRegex: regexp.MustCompile("^/input.*$"),
						Target:      `{{ template "main.userIdentifier" . }}`,
						TargetType:  config.TemplateTargetKeyRewriteTargetType,
					}},
					Templates: &config.TargetTemplateConfig{
						Helpers: []*config.TargetHelperConfigItem{{Path: "../../../templates/_helpers.tpl"}},
					},
				},
			},
			responseHandlerGetRequestMockResult: responseHandlerGetRequestMockResult{
				times: 1,
				res:   reqMock,
			},
			userMockResult: userMock,
			args:           args{key: "/input1/input2/input3"},
			want:           "fake",
		},
		{
			name: "matching with template as target and general helpers with template affectation",
			fields: fields{
				targetCfg: &config.TargetConfig{
					KeyRewriteList: []*config.TargetKeyRewriteConfig{{
						SourceRegex: regexp.MustCompile("^/input.*$"),
						Target: `{{ $main := include "main.userIdentifier" . }}
{{ regexReplaceAll "/input1(/.*)" .Key (printf "/input1/%s${1}" $main) }}`,
						TargetType: config.TemplateTargetKeyRewriteTargetType,
					}},
				},
				generalHelpers: []string{"../../../templates/_helpers.tpl"},
			},
			responseHandlerGetRequestMockResult: responseHandlerGetRequestMockResult{
				times: 1,
				res:   reqMock,
			},
			userMockResult: userMock,
			args:           args{key: "/input1/input2/input3"},
			want:           "/input1/fake/input2/input3",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create go mock controller
			ctrl := gomock.NewController(t)

			// Create mocks
			resHandlerMock := responsehandlermocks.NewMockResponseHandler(ctrl)

			resHandlerMock.EXPECT().GetRequest().
				Times(tt.responseHandlerGetRequestMockResult.times).
				Return(tt.responseHandlerGetRequestMockResult.res)

			ctx := context.TODO()
			ctx = responsehandler.SetResponseHandlerInContext(ctx, resHandlerMock)
			ctx = models.SetAuthenticatedUserInContext(ctx, tt.userMockResult)
			ctx = log.SetLoggerInContext(ctx, log.NewLogger())

			rctx := &bucketReqImpl{
				targetCfg:      tt.fields.targetCfg,
				generalHelpers: tt.fields.generalHelpers,
			}

			got, err := rctx.manageKeyRewrite(ctx, tt.args.key)
			if (err != nil) != tt.wantErr {
				t.Errorf("requestContext.manageKeyRewrite() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if got != tt.want {
				t.Errorf("requestContext.manageKeyRewrite() = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_requestContext_manageKeyRewrite_logs(t *testing.T) {
	const notMatching = "Rewrite key : Key %s isn't matching any source rewrite and is kept unchanged"

	tests := []struct {
		name, prefix, source, want string
		wantLogs                   []string
	}{
		{"no key rewrite list", "/folder1", "", "/folder1/file.html", nil},
		{"source without prefix", "/folder1", "^/file.html$", "/folder1/file.html", []string{fmt.Sprintf(notMatching, "/folder1/file.html")}},
		{"source with leading slash and no prefix", "", "^/file.html$", "file.html", []string{fmt.Sprintf(notMatching, "file.html")}},
		{"matching source", "/folder1", "^/folder1/file.html$", "/new", []string{
			"Rewrite key : Key /folder1/file.html is matching the source rewrite ^/folder1/file.html$",
			"Rewrite key : Key /folder1/file.html have been changed to /new",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logger := &debugRecorder{Logger: log.NewLogger()}
			ctx := log.SetLoggerInContext(context.TODO(), logger)

			tgt := &config.TargetConfig{Bucket: &config.BucketConfig{Prefix: tt.prefix}}
			if tt.source != "" {
				tgt.KeyRewriteList = []*config.TargetKeyRewriteConfig{
					{SourceRegex: regexp.MustCompile(tt.source), Target: "/new", TargetType: config.RegexTargetKeyRewriteTargetType},
				}
			}

			rctx := &bucketReqImpl{targetCfg: tgt}

			key, err := rctx.generateStartKey(ctx, "/file.html")
			require.NoError(t, err)
			got, err := rctx.manageKeyRewrite(ctx, key)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantLogs, logger.messages)
		})
	}
}

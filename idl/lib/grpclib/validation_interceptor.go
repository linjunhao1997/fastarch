package grpclib

import (
	"buf.build/go/protovalidate"
	"context"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

// ValidationUnaryServerInterceptor 校验请求字段约束。
// protovalidate 的原始错误没有 gRPC 状态码，直传会被网关当成 Unknown → HTTP 500，
// 让"少填了一个必填项"看起来像服务端故障；这里统一包装成 InvalidArgument 映射 400。
func ValidationUnaryServerInterceptor(ctx context.Context, req interface{}, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
	msg, ok := req.(proto.Message)
	if !ok {
		return req, nil
	}
	if err := protovalidate.Validate(msg); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	return handler(ctx, req)
}

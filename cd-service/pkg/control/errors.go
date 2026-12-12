package control

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	apierrors "k8s.io/apimachinery/pkg/api/errors"

	cderr "cd-service/pkg/runtime/docker"
)

// 领域错误：服务层内部返回，统一由 statusError 映射成 gRPC 状态码。
var (
	// ErrNotFound 目标容器/镜像/工作负载/Pod/集群不存在。
	ErrNotFound = errors.New("资源不存在")
	// ErrInvalid 参数非法（如构建目录越界、副本数为负）。
	ErrInvalid = errors.New("参数非法")
	// ErrUnavailable 运行时不可达（Docker Engine 或 K8s API Server 连不上）。
	ErrUnavailable = errors.New("运行时不可达")
)

// statusError 把领域错误与底层错误统一翻译成带码的 gRPC 错误，
// 让 gateway 侧统一输出 {"code":<grpc码>,"message":...}。
func statusError(err error) error {
	if err == nil {
		return nil
	}
	var st *status.Status
	switch {
	case errors.Is(err, ErrNotFound), errors.Is(err, cderr.ErrNotFound), apierrors.IsNotFound(err):
		st = status.New(codes.NotFound, err.Error())
	case errors.Is(err, ErrInvalid):
		st = status.New(codes.InvalidArgument, err.Error())
	case errors.Is(err, ErrUnavailable), errors.Is(err, context.DeadlineExceeded):
		st = status.New(codes.Unavailable, err.Error())
	case apierrors.IsAlreadyExists(err):
		st = status.New(codes.AlreadyExists, err.Error())
	case apierrors.IsForbidden(err):
		st = status.New(codes.PermissionDenied, err.Error())
	default:
		st = status.New(codes.Internal, err.Error())
	}
	return st.Err()
}

func notFound(what, name string) error {
	return fmt.Errorf("%w：%s %s", ErrNotFound, what, name)
}

package main

import (
	"context"
	"fmt"
	"os"
	"time"

	iam_v1 "github.com/linjunhao1997/idl/pb/iam"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

func main() {
	addr := "127.0.0.1:9090"
	if len(os.Args) > 1 {
		addr = os.Args[1]
	}
	token := os.Getenv("FLOW_TOKEN")
	code := "flow.task.create"
	if len(os.Args) > 2 {
		code = os.Args[2]
	}
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		fmt.Println("dial err:", err)
		return
	}
	defer conn.Close()
	c := iam_v1.NewAuthorizationServiceClient(conn)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	ctx = metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token, "x-fa-app-code", "flow")
	resp, err := c.CheckPermission(ctx, &iam_v1.CheckPermissionRequest{PermissionCode: code})
	if err != nil {
		fmt.Println("rpc err:", err)
		return
	}
	fmt.Printf("ok=%v dataAppId=%d\n", resp.GetOk(), resp.GetDataAppId())
}

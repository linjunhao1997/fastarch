package control

import (
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	cd_v1 "github.com/linjunhao1997/idl/pb/cd"
)

func validInput() *cd_v1.PipelineInput {
	return &cd_v1.PipelineInput{
		Code:            "demo-api",
		Name:            "Demo API",
		Image:           "demo/api",
		RepoUrl:         "github.com/acme/demo",
		BuildContext:    "services/demo",
		ContainerPort:   8080,
		HealthPath:      "/healthz",
		VersionStrategy: "commit",
	}
}

func TestValidatePipelineAcceptsValid(t *testing.T) {
	repo, err := (&ReleaseService{}).validatePipeline(validInput())
	if err != nil {
		t.Fatalf("valid input rejected: %v", err)
	}
	if repo != "https://github.com/acme/demo" {
		t.Fatalf("repo=%q want normalized https URL", repo)
	}
}

func TestValidatePipelineRejectsBadFields(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*cd_v1.PipelineInput)
		want   codes.Code
	}{
		{"code", func(p *cd_v1.PipelineInput) { p.Code = "bad code" }, codes.InvalidArgument},
		{"name", func(p *cd_v1.PipelineInput) { p.Name = "  " }, codes.InvalidArgument},
		{"image", func(p *cd_v1.PipelineInput) { p.Image = "demo api" }, codes.InvalidArgument},
		{"port", func(p *cd_v1.PipelineInput) { p.ContainerPort = 0 }, codes.InvalidArgument},
		{"health", func(p *cd_v1.PipelineInput) { p.HealthPath = "healthz" }, codes.InvalidArgument},
		{"strategy", func(p *cd_v1.PipelineInput) { p.VersionStrategy = "branch" }, codes.InvalidArgument},
		{"secret", func(p *cd_v1.PipelineInput) { p.WebhookSecret = "short" }, codes.InvalidArgument},
		{"repo-empty", func(p *cd_v1.PipelineInput) { p.RepoUrl = "" }, codes.InvalidArgument},
		{"repo-local", func(p *cd_v1.PipelineInput) { p.RepoUrl = "D:\\fastarch" }, codes.InvalidArgument},
		{"repo-file", func(p *cd_v1.PipelineInput) { p.RepoUrl = "file:///D:/fastarch" }, codes.InvalidArgument},
		{"context", func(p *cd_v1.PipelineInput) { p.BuildContext = "../outside" }, codes.InvalidArgument},
		{"context-absolute", func(p *cd_v1.PipelineInput) { p.BuildContext = t.TempDir() }, codes.InvalidArgument},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := validInput()
			tc.mutate(in)
			_, err := (&ReleaseService{}).validatePipeline(in)
			if status.Code(err) != tc.want {
				t.Fatalf("err=%v code=%v want=%v", err, status.Code(err), tc.want)
			}
		})
	}
}

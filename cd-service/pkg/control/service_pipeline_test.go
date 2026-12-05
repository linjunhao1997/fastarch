package control

import (
	"path/filepath"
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
		BuildContext:    "services/demo",
		ContainerPort:   8080,
		HealthPath:      "/healthz",
		VersionStrategy: "commit",
	}
}

func TestValidatePipelineAcceptsValid(t *testing.T) {
	s := &ReleaseService{workDir: t.TempDir()}
	if err := s.validatePipeline(validInput()); err != nil {
		t.Fatalf("valid input rejected: %v", err)
	}
}

func TestValidatePipelineRejectsBadFields(t *testing.T) {
	work := t.TempDir()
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
		{"context", func(p *cd_v1.PipelineInput) { p.BuildContext = "../outside" }, codes.InvalidArgument},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := validInput()
			tc.mutate(in)
			err := (&ReleaseService{workDir: work}).validatePipeline(in)
			if status.Code(err) != tc.want {
				t.Fatalf("err=%v code=%v want=%v", err, status.Code(err), tc.want)
			}
		})
	}
}

func TestValidateBuildContextAllowsAbsoluteInside(t *testing.T) {
	work := t.TempDir()
	in := validInput()
	in.BuildContext = filepath.Join(work, "services", "demo")
	s := &ReleaseService{workDir: work}
	if err := s.validateBuildContext(in.Code, in.BuildContext); err != nil {
		t.Fatalf("absolute inside work_dir rejected: %v", err)
	}
}

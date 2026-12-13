package conf

import (
	"os"
	"testing"
)

// TestExpandMQURLExpandsSecret 保证 broker 口令能从环境变量注入，不必写进仓库。
func TestExpandMQURLExpandsSecret(t *testing.T) {
	t.Setenv("RABBITMQ_USER", "fastarch")
	t.Setenv("RABBITMQ_PASSWORD", "s3cret")
	c := &Config{}
	c.Sender.MQ.URL = "amqp://${RABBITMQ_USER}:${RABBITMQ_PASSWORD}@172.17.0.1:5672/"
	if err := c.ExpandMQURL(); err != nil {
		t.Fatalf("expand: %v", err)
	}
	want := "amqp://fastarch:s3cret@172.17.0.1:5672/"
	if c.Sender.MQ.URL != want {
		t.Fatalf("url=%q want %q", c.Sender.MQ.URL, want)
	}
}

// TestExpandMQURLRejectsMissingVar：缺变量要报错，不能拼出半截地址。
func TestExpandMQURLRejectsMissingVar(t *testing.T) {
	os.Unsetenv("RABBITMQ_PASSWORD")
	c := &Config{}
	c.Sender.MQ.URL = "amqp://fastarch:${RABBITMQ_PASSWORD}@172.17.0.1:5672/"
	if err := c.ExpandMQURL(); err == nil {
		t.Fatal("want error for missing env")
	}
}

// TestExpandMQURLLeavesPlainURLAlone：没占位符的地址保持原样（本地直连场景）。
func TestExpandMQURLLeavesPlainURLAlone(t *testing.T) {
	c := &Config{}
	c.Sender.MQ.URL = "amqp://fastarch:fastarch@127.0.0.1:5672/"
	if err := c.ExpandMQURL(); err != nil {
		t.Fatalf("expand: %v", err)
	}
	if c.Sender.MQ.URL != "amqp://fastarch:fastarch@127.0.0.1:5672/" {
		t.Fatalf("url=%q", c.Sender.MQ.URL)
	}
}

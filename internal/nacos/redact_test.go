package nacos

import (
	"strings"
	"testing"
)

func TestRedactAndValidateSyntax(t *testing.T) {
	yamlSample := `
server:
  port: 8080
database:
  dsn: postgres://admin:SuperSecretPass99@10.0.0.8:5432/prod
  password: my-db-password
  password_min_length: 8
auth:
  jwt_secret: top-secret-key
  token_ttl: 3600
`
	if err := ValidateSyntax("yaml", yamlSample); err != nil {
		t.Fatalf("合法 YAML 不应校验失败: %v", err)
	}
	if err := ValidateSyntax("yaml", "a: [1, 2\n"); err == nil {
		t.Fatal("非法 YAML 应校验失败")
	}

	redacted := RedactContent("yaml", yamlSample)
	if strings.Contains(redacted, "SuperSecretPass99") || strings.Contains(redacted, "my-db-password") || strings.Contains(redacted, "top-secret-key") {
		t.Fatalf("敏感凭据未彻底脱敏:\n%s", redacted)
	}
	if !strings.Contains(redacted, "password_min_length: 8") || !strings.Contains(redacted, "token_ttl: 3600") {
		t.Fatalf("非敏感阈值配置不应被误脱敏:\n%s", redacted)
	}
	if !strings.Contains(redacted, "postgres://admin:[REDACTED]@10.0.0.8:5432/prod") {
		t.Fatalf("DSN 内嵌密码应精准脱敏:\n%s", redacted)
	}

	propsSample := "db.host=10.0.0.1\ndb.password=secret123\ntoken.ttl=600"
	redactedProps := RedactContent("properties", propsSample)
	if strings.Contains(redactedProps, "secret123") || !strings.Contains(redactedProps, "token.ttl=600") {
		t.Fatalf("Properties 脱敏结果异常:\n%s", redactedProps)
	}
}

func TestDiffConfigsStructured(t *testing.T) {
	baseYAML := `
server:
  port: 8080
feature:
  new_pay: true
  legacy_flag: on
database:
  password: dev-password
`
	targetYAML := `
server:
  port: 80
feature:
  legacy_flag: off
extra:
  prod_only: yes
database:
  password: prod-password
`
	rep, err := DiffConfigs("yaml", baseYAML, "yaml", targetYAML)
	if err != nil {
		t.Fatalf("DiffConfigs 失败: %v", err)
	}
	if len(rep.Added) != 1 || rep.Added[0].Key != "extra.prod_only" {
		t.Fatalf("Added 结果异常: %+v", rep.Added)
	}
	if len(rep.Removed) != 1 || rep.Removed[0].Key != "feature.new_pay" {
		t.Fatalf("Removed（目标缺失键）结果异常: %+v", rep.Removed)
	}
	if len(rep.Modified) != 3 {
		t.Fatalf("期望 3 项修改（port / legacy_flag / password），实际 %+v", rep.Modified)
	}
	for _, m := range rep.Modified {
		if m.Key == "database.password" && (strings.Contains(m.BaseValue, "dev-password") || strings.Contains(m.TargetVal, "prod-password")) {
			t.Fatalf("Diff 输出的敏感字段必须脱敏: %+v", m)
		}
	}
}

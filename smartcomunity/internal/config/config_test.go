package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
)

func TestAISettingsLoadedFromEnvironment(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "config")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "dev.yaml"), []byte("ai:\n  model: old-model\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	viper.Reset()
	t.Cleanup(viper.Reset)
	prior := Conf
	t.Cleanup(func() { Conf = prior })
	t.Setenv("COMMUNITY_DB_DSN", "fixture-dsn")
	t.Setenv("COMMUNITY_JWT_SECRET", "configuration-signing-key-for-tests")
	t.Setenv("COMMUNITY_AI_MODEL", "assistant-model")
	t.Setenv("COMMUNITY_AI_REPORT_MODEL", "report-model")
	t.Setenv("COMMUNITY_AI_VISION_MODEL", "vision-model")
	t.Setenv("COMMUNITY_AI_ENABLE_THINKING", "false")
	Init("dev")
	if Conf.AI.Model != "assistant-model" || Conf.AI.ReportModel != "report-model" || Conf.AI.GarbageModel != "vision-model" ||
		Conf.AI.EnableThinking == nil || *Conf.AI.EnableThinking {
		t.Fatal("AI environment overrides not applied")
	}
}

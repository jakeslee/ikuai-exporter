package pkg

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
)

func TestLegacySDKLogRedaction(t *testing.T) {
	logger := logrus.New()
	var output bytes.Buffer
	logger.SetOutput(&output)
	logger.AddHook(legacyLogRedaction{})
	for _, message := range []string{"request error", "unmarshal body error", "failed to invoke ikuai", "session timeout", "login successful", "failed to log in"} {
		logger.WithFields(logrus.Fields{"result": "secret-body", "response": "secret-cookie", "message": "secret-upstream-message", "URL": "http://secret-token@example.test", "username": "secret-user"}).WithError(errors.New("secret-error")).Warn(message)
	}
	if strings.Contains(output.String(), "secret-") {
		t.Fatal("legacy SDK secret leaked")
	}
	if !strings.Contains(output.String(), "failed to log in") {
		t.Fatal("safe diagnostic missing")
	}
	output.Reset()
	logger.WithField("collector", "system").Info("collection complete")
	if !strings.Contains(output.String(), "collector=system") {
		t.Fatal("unrelated metadata was removed")
	}
}

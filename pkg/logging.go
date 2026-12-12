package pkg

import (
	"sync"

	"github.com/sirupsen/logrus"
)

var legacyLogRedactionOnce sync.Once

// InstallLegacyLogRedaction removes untrusted response bodies and credential-bearing
// fields emitted by the pinned legacy SDK. Its HTTP debug mode must remain disabled.
// The hook is limited to the SDK's known messages so exporter diagnostics retain
// their normal structured metadata.
func InstallLegacyLogRedaction() {
	legacyLogRedactionOnce.Do(func() { logrus.AddHook(legacyLogRedaction{}) })
}

type legacyLogRedaction struct{}

func (legacyLogRedaction) Levels() []logrus.Level { return logrus.AllLevels }
func (legacyLogRedaction) Fire(entry *logrus.Entry) error {
	switch entry.Message {
	case "request error", "unmarshal body error", "failed to invoke ikuai", "session timeout", "login successful", "failed to log in":
		entry.Data = logrus.Fields{}
	}
	return nil
}

package config

import (
	"fmt"
	"sort"
	"strings"
)

// removedFileKeyOrder fixes the order in which ignored removed-feature keys
// are listed, independent of map iteration order.
var removedFileKeyOrder = []string{
	"browserEnabled", "browserWorkerPath", "browserChromiumPath", "agentHooksDir",
}

// RemovedConfigKeysWarning returns the single startup warning line describing
// tolerated-and-ignored removed-feature keys in the effective configuration,
// or "" when none are present. The line is not newline-terminated; the caller
// logs it.
func RemovedConfigKeysWarning(keys []string) string {
	if len(keys) == 0 {
		return ""
	}
	ordered := append([]string(nil), keys...)
	sort.SliceStable(ordered, func(i, j int) bool {
		rank := func(k string) int {
			for i, name := range removedFileKeyOrder {
				if name == k {
					return i
				}
			}
			return len(removedFileKeyOrder)
		}
		return rank(ordered[i]) < rank(ordered[j])
	})
	quoted := make([]string, len(ordered))
	for i, key := range ordered {
		quoted[i] = fmt.Sprintf("%q", key)
	}
	return fmt.Sprintf("level=WARN event=removed_config_keys_ignored keys=%s message=%q",
		strings.Join(quoted, ","),
		"removed config keys are ignored; the features they configured were removed and these keys are no longer used")
}

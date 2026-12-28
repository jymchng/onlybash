package runtime

import (
	"os/exec"
	"sync"
)

// onlyPython3 says that this machine has python3 and no python, as many Linux
// systems do. In two of three long tasks of card #457 the model typed python
// first.
var onlyPython3 = sync.OnceValue(func() bool {
	if _, err := exec.LookPath("python"); err == nil {
		return false
	}
	_, err := exec.LookPath("python3")
	return err == nil
})

package health

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const checkoutBinaryShadowCheck = "checkout_binary_shadow"

func isCommandemCheckout(dir string) bool {
	file, err := os.Open(filepath.Join(dir, "go.mod"))
	if err != nil {
		return false
	}
	defer file.Close()
	for scanner := bufio.NewScanner(file); scanner.Scan(); {
		fields := strings.Fields(scanner.Text())
		if len(fields) >= 2 && fields[0] == "module" {
			return strings.Trim(fields[1], `"`) == "github.com/CommandemAI/commandem"
		}
	}
	return false
}

// checkCheckoutBinaryShadow reports observed PATH precedence from this
// project directory. A root make build is expected. The check warns only when
// a distinct outside candidate appears later on the same PATH.
func checkCheckoutBinaryShadow(dir string) Result {
	result := Result{Name: checkoutBinaryShadowCheck, Status: StatusSkip}
	if runtime.GOOS == "windows" {
		result.Message = "Windows executable search is outside this PATH check"
		return result
	}
	checkout, err := filepath.Abs(dir)
	if err == nil {
		checkout, err = filepath.EvalSymlinks(checkout)
	}
	if err != nil {
		result.Message = "checkout path could not be resolved"
		return result
	}
	local := filepath.Join(checkout, "commandem")
	localTarget, err := filepath.EvalSymlinks(local)
	if os.IsNotExist(err) {
		result.Status, result.Message = StatusPass, "no checkout binary"
		return result
	}
	if err != nil {
		result.Message = "checkout binary path could not be resolved"
		return result
	}
	if !insideCheckout(checkout, localTarget) {
		result.Status, result.Message = StatusPass, "checkout entry points to a CLI outside the checkout"
		return result
	}
	localInfo, err := os.Stat(localTarget)
	if err != nil {
		result.Message = "checkout binary could not be inspected"
		return result
	}

	var selected string
	for _, entry := range filepath.SplitList(os.Getenv("PATH")) {
		if !filepath.IsAbs(entry) {
			entry = filepath.Join(checkout, entry)
		}
		candidate, err := exec.LookPath(filepath.Join(entry, "commandem"))
		if err != nil {
			continue
		}
		target, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			result.Message = "PATH candidate could not be resolved"
			return result
		}
		info, err := os.Stat(target)
		if err != nil {
			result.Message = "PATH candidate could not be inspected"
			return result
		}
		same := os.SameFile(info, localInfo)
		if selected == "" {
			if !same {
				result.Status, result.Message = StatusPass, "PATH selects "+candidate+" ahead of the checkout binary"
				return result
			}
			selected = candidate
			continue
		}
		if !same && !insideCheckout(checkout, target) {
			result.Status = StatusFail
			result.Message = fmt.Sprintf("PATH in this checkout selects %s before the outside candidate %s", selected, candidate)
			result.FixHint = "Put " + filepath.Dir(candidate) + " earlier on PATH for this checkout."
			return result
		}
	}
	if selected != "" {
		result.Message = "PATH selects the checkout binary and has no later executable outside the checkout"
	} else {
		result.Message = "PATH has no executable commandem candidate"
	}
	return result
}

func insideCheckout(checkout, target string) bool {
	relative, err := filepath.Rel(checkout, target)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

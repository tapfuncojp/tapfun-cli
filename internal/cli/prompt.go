package cli

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

// promptLine asks on stderr and reads one line from stdin.
func promptLine(question string) (string, error) {
	fmt.Fprint(os.Stderr, question)
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func promptYesNo(question string) (bool, error) {
	a, err := promptLine(question)
	if err != nil {
		return false, err
	}
	a = strings.ToLower(a)
	return a == "y" || a == "yes", nil
}

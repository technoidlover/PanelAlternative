package node

import (
	"regexp"
	"strings"
)

var java21Version = regexp.MustCompile(`(?m)^(?:openjdk|java) version "21(?:[.][0-9]+)*(?:[+][A-Za-z0-9.-]+)?"`)
var aspnet10Version = regexp.MustCompile(`^10\.0\.[0-9]+$`)

func matchesManagedRuntime(runtimeID string, output []byte) bool {
	if runtimeID == RuntimeJava {
		return java21Version.Match(output)
	}
	if runtimeID == RuntimeDotnet {
		for _, line := range strings.Split(string(output), "\n") {
			fields := strings.Fields(line)
			if len(fields) == 3 && fields[0] == "Microsoft.AspNetCore.App" && aspnet10Version.MatchString(fields[1]) && strings.HasPrefix(fields[2], "[/") && strings.HasSuffix(fields[2], "]") {
				return true
			}
		}
	}
	return false
}

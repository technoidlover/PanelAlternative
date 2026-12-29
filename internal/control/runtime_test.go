package control

import "testing"

func TestRuntimeValidation(t *testing.T) {
	for _, v := range []runtimeConfig{{Runtime: "php"}, {Runtime: "node"}, {Runtime: "node", Entrypoint: "dist/main.mjs"}, {Runtime: "static"}} {
		if e := v.normalize(); e != nil {
			t.Fatalf("valid config %+v: %v", v, e)
		}
	}
	for _, v := range []runtimeConfig{{Runtime: "node", Version: "18"}, {Runtime: "php", Version: "9.0"}, {Runtime: "static", Entrypoint: "server.js"}, {Runtime: "node", Entrypoint: "../other/server.js"}, {Runtime: "node", Entrypoint: "/root/server.js"}, {Runtime: "node", Entrypoint: "a\\server.js"}, {Runtime: "node", Entrypoint: "server.js --inspect"}, {Runtime: "node", Entrypoint: ".hidden/server.js"}, {Runtime: "node", Entrypoint: "server.php"}, {Runtime: "php", Entrypoint: "index.php"}} {
		if e := v.normalize(); e == nil {
			t.Fatalf("accepted unsafe runtime config %+v", v)
		}
	}
}

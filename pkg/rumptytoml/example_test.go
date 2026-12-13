package rumptytoml_test

import (
	"fmt"

	"github.com/cloverworks-hq/rumpty-cli/pkg/rumptytoml"
)

func ExampleParse() {
	cfg, err := rumptytoml.Parse([]byte(`
root = "apps/api"

[run]
port = 8080

[env]
NODE_ENV = "production"
`))
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(*cfg.Root, *cfg.Run.Port, cfg.Run.Command == nil, cfg.Env["NODE_ENV"])

	_, err = rumptytoml.Parse([]byte(`
[run]
prot = 8080

[env]
STRIPE_SECRET = "sk_live"
`))
	fmt.Println(err)
	// Output:
	// apps/api 8080 true production
	// rumpty.toml:3: unknown key "prot" in [run]; did you mean "port"?
	// rumpty.toml:6: STRIPE_SECRET looks like a secret; set it with rumpty deploy env set instead, which stores new values as secret
}

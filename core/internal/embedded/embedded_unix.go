//go:build !windows

package embedded

import _ "embed"

//go:embed bin/frpc
var FrpcData []byte

const FrpcFileName = "frpc"

//go:build windows

package embedded

import _ "embed"

//go:embed bin/frpc.exe
var FrpcData []byte

const FrpcFileName = "frpc.exe"

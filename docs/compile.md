# 关于编译

众所周知，GitHub actions这几天是开不出来`macos-latest`的机器了，所以各位macOS用户请自行编译。

而windows用户则只能退化成客户端，因为windows不会暴露标准的pam。

## 开始编译

需准备最新稳定版 Go。Linux 服务端通过 CGO 调用 PAM，请先安装与目标架构和 libc 匹配的开发包。

- Debian / Ubuntu 运行 `sudo apt-get install build-essential libpam0g-dev`。
- Alpine（musl）运行 `apk add build-base linux-pam-dev`。
- macOS运行 `xcode-select --install`。

```bash
git clone https://github.com/orgmio/qcsh.git
cd qcsh/
CGO_ENABLED=1 go build
```

最终会产生`qcsh`或`qcsh.exe`为可执行文件。

你可能会问下文哪去了，这就已经写完了，go的编译十分的简单。

## 对于开发者

### Chromium 握手依赖

`go.mod` 通过 `replace` 使用仓库内的 `third_party/quic-go`。该目录取自 `github.com/apernet/quic-go` 的 `v0.67.1-0.20261224231705-6f76cf5b5d74`，仅保留构建相关源码、模块文件和许可证。编译时请保留此目录。

上游 ChromeParrot 的签名列表不包含 QCSH 主机证书所需的 Ed25519。本地仅在 `internal/handshake/chrome_client_hello.go` 的签名列表中追加了 `utls.Ed25519`。升级时请同步检查该修改并运行 `go test -count=1 ./...`。

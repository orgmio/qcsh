# 关于编译

众所周知，GitHub Actions是开不出来`macos-latest`的机器了，所以各位macOS用户请自行编译。

而windows用户则只能退化成客户端，因为windows不会暴露标准的PAM。

在类Unix或Unix上编译时，一定要打开CGO，否则就会退化成纯客户端。

## 开始编译

需准备最新稳定版 Go 还有一个 git。

Linux 服务端通过 CGO 调用 PAM，请先安装与目标架构和 libc 匹配的开发包。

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

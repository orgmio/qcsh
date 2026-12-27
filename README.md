# QCSH (QUICShell)

一个抗丢包且开源的服务器远程连接工具。

## 🚀 快速开始

### ⚙️ 对于服务端

只需要简单起个配置文件`/etc/qcsh/config.toml`。

它的内容像这样:
```toml
[server]
listen="0.0.0.0"
port=59
```

> quickshell默认工作在UDP 59端口。

然后作为服务或者直接运行二进制

```bash
qcsh username@IP "password"
```


## ⚖️ LICENSE

这个项目基于[GNU AGPL-v3-or-later](LICENSE)授权。

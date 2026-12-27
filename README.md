# QCSH (QUICShell)

一个抗丢包且开源的服务器远程连接工具。

## 🚀 快速开始

通常，QUICShell默认既可以作为客户端也可以作为服务端，取决于你的命令。

### ⚙️ 对于服务端

只需要简单起个配置文件`/etc/qcsh/config.toml`。

它的内容像这样:
```toml
[server]
listen="0.0.0.0"
port=2159
```

> QUICShell默认工作在UDP 2159端口。

然后作为服务或者直接运行二进制

### ⚙️ 对于客户端

连接其他服务器

```bash
qcsh username@IP
# 此处会要求你输入密码
```

## ⚖️ LICENSE

这个项目基于[GNU AGPL-v3-or-later](LICENSE)授权。

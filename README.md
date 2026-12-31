# QCSH (QUICShell)

一个抗丢包且开源的服务器远程连接工具。

一个人，一个AI，一个晚上，一个奇迹。

## 🚀 快速开始

![qcsh重连](https://cdn.jsdelivr.net/gh/orgmio/qcsh@main/docs/reconnect.png)

安装（目前只支持用systemd的Linux）：

```bash
wget -O qcsh.sh https://raw.githubusercontent.com/orgmio/qcsh/main/docs/scripts/qcsh.sh
sh qcsh.sh
```

通常，QUICShell默认既可以作为客户端也可以作为服务端，取决于你的命令。

如果希望获取文档，请转到[docs](https://github.com/orgmio/qcsh/tree/main/docs)。

## ⚙️ 工作原理

十分的简单，只不过是用QUIC自带的特性外加BBR拥塞控制和已经有的go pty实现。

被我用AI撮合在了一起就成了这个样子。

## ⚖️ LICENSE

这个项目基于[GNU AGPL-v3-or-later](LICENSE)授权。

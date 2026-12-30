# QCSH (QUICShell)

一个抗丢包且开源的服务器远程连接工具。

一个人，一个AI，一个晚上，一个奇迹。

## 🚀 快速开始

通常，QUICShell默认既可以作为客户端也可以作为服务端，取决于你的命令。

![qcsh重连](https://cdn.jsdelivr.net/gh/orgmio/qcsh@main/docs/reconnect.png)

下面是简短的配置文件示例，如希望获得更全面的文档，请转到[docs](https://github.com/orgmio/qcsh/tree/main/docs)。

### ⚙️ 对于服务端

先建好`/etc/qcsh`目录，再运行`qcsh server`，首次启动会自动生成`/etc/qcsh/config.toml`。

默认的服务端配置如下。

> QUICShell默认工作在UDP 2159端口。

```toml
[server]
listen = "0.0.0.0"
port = 2159
work_dir = "/etc/qcsh"
```

### ⚙️ 对于客户端

```bash
qcsh root@127.0.0.1
```

QCSH 在识别到命令行提示符并确认本行首次回显后，会立即在本地显示后续逐键输入的英文、数字、符号和退格。预测可能出错，输入敏感内容前可以关掉。

```bash
qcsh --predict=false root@127.0.0.1
```

## ⚖️ LICENSE

这个项目基于[GNU AGPL-v3-or-later](LICENSE)授权。

# 如何安装qcsh

## Linux

用root执行，脚本会根据架构和libc自动选择版本。

```sh
wget -O qcsh.sh https://raw.githubusercontent.com/orgmio/qcsh/main/docs/scripts/qcsh.sh
sh qcsh.sh
```

AMD64 和 ARM64 均提供 glibc 和 musl 版。

如果你有特殊需要请尝试自己编译，详见同目录的`compile.md`。

## 更新

用 root 执行以下命令，更新到最新发布版。

```sh
wget -O qcsh.sh https://raw.githubusercontent.com/orgmio/qcsh/main/docs/scripts/qcsh.sh
sh qcsh.sh -u
```

更新只替换 `/usr/bin/qcsh`，保留配置、证书、密钥和 systemd 服务文件。

**更新后会自动重启正在运行的 systemd 服务，当前连接会断开。**

已停止的服务不会启动。下载文件与本机程序完全相同时跳过更新和重启。手动启动的服务端需要自行重启。

新版服务端新生成的自签证书有效期为 100 年。

已有的 QUICShell 自签证书到期后，服务端会在启动时或下一次 TLS 握手时自动用原私钥续签 100 年，主机指纹保持不变。

## 卸载

用 root 执行以下命令，卸载qcsh。

```sh
wget -O qcsh.sh https://raw.githubusercontent.com/orgmio/qcsh/main/docs/scripts/qcsh.sh
sh qcsh.sh -r
```

手动移除配置文件目录

```bash
rm -rf /etc/qcsh/
```

## 启动服务端

用systemd的直接启动并设置开机自启即可。

```sh
systemctl enable --now qcsh
```

查看运行状态和日志。

```sh
systemctl status qcsh
journalctl -u qcsh -f
```

配置了日志文件就去对应的文件里看。改完配置后执行`systemctl restart qcsh`，当前连接会断开。

没用systemd的直接运行`qcsh server`。

默认监听UDP的2159端口，配置文件详见[这里](config.md)。

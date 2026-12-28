# 如何安装qcsh

## Linux

用root执行，脚本会自己选架构、libc和优化等级。

```sh
wget -O install.sh https://raw.githubusercontent.com/orgmio/qcsh/main/docs/scripts/install.sh &&
sh install.sh
```

判断不出优化等级就用通用版。

ARM64目前只提供glibc版，确认支持ARMv9.2时才会选优化版。

如果你有特殊需要请尝试自己编译。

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

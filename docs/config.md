# QUICShell 配置文件详解

QUICShell使用TOML作为配置文件格式，默认读写`/etc/qcsh/config.toml`。

## 字段

```toml
[log]
[server]
[auth]
[session]
[transport]
```

## 日志记录

```toml
[log]
enabled = true
level = "info"
dir = "/etc/qcsh/log.log"
```

`enabled`是否开启日志记录。

`level`日志等级，可选`info`、`warn`和`error`。想看连接和断开记录就用`info`。

`dir`填了路径就只写日志文件，留空或不写就只输出到控制台。

## 服务端配置

找不到配置文件时会自动生成默认配置。生成失败或工作目录不存在则报错。

```toml
[server]
listen = "0.0.0.0"
port = 2159
work_dir = "/etc/qcsh"
```

`listen`监听地址，默认监听所有IPv4地址。

`port`监听端口，默认为UDP的`2159`。

`work_dir`证书和私钥的存放目录，默认为`/etc/qcsh`。

## 身份认证

```toml
[auth]
password = true
public_key = true
permit_root_login = true
max_attempts = 5
```

`password`是否允许密码登录。

`public_key`是否允许公钥登录。

`permit_root_login`是否允许以root用户登录。

`max_attempts`同一来源允许连续登录失败的次数。

新开终端时会显示系统欢迎信息。有上次登录记录就显示`Last login`，没有就不显示。重连和单次命令不会重复显示。

## 会话管理

```toml
[session]
max_connections = 256
max_sessions_per_user = 10
idle_timeout = "3m"
resume_timeout = "90s"
resume_buffer = "256KiB"
```

`max_connections`服务端最大连接数，默认为256，最大1024。

`max_sessions_per_user`每个用户的最大会话数，默认为10，最大100。

`idle_timeout`会话多久没有输入输出后自动断开，默认为3分钟，最大60分钟。

`resume_timeout`断线后保留会话的时间，默认为90秒，最大120秒。

`resume_buffer`断线恢复时每个会话的输出缓冲区大小，默认为256KiB，最大1MiB。

## 传输

```toml
[transport]
compression = true
```

`compression`是否启用Brotli压缩，默认启用，客户端加`-C`使用。

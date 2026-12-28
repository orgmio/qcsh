# QUICShell 配置文件详解

QUICShell使用toml作为配置文件格式。

提供的选项：

```toml
[server]
listen = "0.0.0.0"
port = 2159
directory = "/etc/qcsh"

[auth]
password = true
public_key = true
permit_root_login = false
allow_users = []
deny_users = []
max_attempts = 5

[session]
max_connections = 256
max_sessions_per_user = 10
idle_timeout = "30m"
resume_timeout = "2m"
resume_buffer = "256KiB"

[transport]
congestion = "bbr"
compression = false

[log]
level = "info"
format = "text"
audit = true
```


# QCSH 密钥登录

服务端需要 CGO 和 PAM 检查系统账户状态。

## 1. 客户端生成密钥

```sh
qcsh keygen
cat ~/.qcsh/id_ed25519.key.pub
```

复制以 `qcsh-ed25519` 开头的完整一行。私钥 `~/.qcsh/id_ed25519.key` 未加密，仅保存在客户端，权限设为 600。

## 2. 服务端添加公钥

以目标账号登录服务器，执行以下命令，粘贴公钥后按回车，再按 Ctrl+D。

```sh
mkdir -p ~/.qcsh
chmod 700 ~/.qcsh
touch ~/.qcsh/authorized_keys
chmod 600 ~/.qcsh/authorized_keys
cat >> ~/.qcsh/authorized_keys
```

每行一把公钥，可在行尾用空格加设备备注。删除对应行即可撤销后续登录权限，无需重启。白名单路径不允许符号链接或组和其他用户写入。

只有需要完整 root 权限的密钥才应加入 root 的名单。

## 3. 客户端连接

```sh
qcsh root@host
qcsh -i ~/.qcsh/id_ed25519.key root@host
qcsh --password root@host
```

首次连接先核对服务端指纹。默认私钥不存在时提示输入系统密码。如果密钥被拒绝，请检查目标账号和白名单，或显式使用 `--password`。

如果已保存的主机指纹发生变化，客户端会显示新旧指纹。请先向服务端管理员核实。直接回车或输入 `y`、`yes` 仅放行本次连接，输入 `n`、`no` 退出。原指纹会保留，非交互连接和自动重连遇到指纹变化时仍会拒绝连接。

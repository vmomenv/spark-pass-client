# Spark Pass Deepin Sync Daemon

Go 1.27 会话级守护进程，替代缺失的 `/usr/lib/deepin-deepinid-daemon/deepin-deepinid-daemon`。

## 构建

```bash
cd daemon
go build ./...
go test ./...
```

## 安装

```bash
sudo ./scripts/install-dev.sh
systemctl --user daemon-reload
systemctl --user enable --now spark-pass-deepin-sync.service
```

安装内容：

- `/usr/lib/deepin-deepinid-daemon/deepin-deepinid-daemon`
- `/usr/bin/spark-pass-sync`
- `com.deepin.sync.Daemon` / `com.deepin.deepinid` D-Bus 激活文件
- 用户级 systemd unit

## 配置

环境变量：

```text
SPARK_PASS_SYNC_ISSUER=https://passport.spark-app.store
SPARK_PASS_SYNC_CLIENT_ID=deepin-sync
SPARK_PASS_SYNC_SERVER=https://sync.spark-app.store
SPARK_PASS_SYNC_REDIRECT_URI=http://127.0.0.1:53683/callback
SPARK_PASS_SYNC_STATE_DIR=~/.local/state/spark-pass-sync
SPARK_PASS_SYNC_KEYRING_SERVICE=spark-pass-deepin-sync
```

本地开发时把 issuer/server 指向 `http://localhost:3000` 与
`http://localhost:4200`。

## 设备注册

首次登录自动注册设备，返回一次性恢复码。新增设备时二选一：

- 已登录设备在服务端批准；
- 设置 `SPARK_PASS_SYNC_RECOVERY_CODE` 后登录。

查看当前恢复码：

```bash
spark-pass-sync recovery-code
```

## 命令行

```bash
spark-pass-sync status
spark-pass-sync login
spark-pass-sync logout
spark-pass-sync sync
```

## 安全

- 令牌保存在系统密钥环（不可用时回退到 `0600` 文件）。
- 日志不记录 Wi‑Fi 密码、Access Token、Refresh Token 或 Device Token。
- 新设备首次同步先采用远端配置，避免覆盖已有 Wi‑Fi 密码。
- Wi‑Fi 载荷由服务端 AES-256-GCM 加密存储。

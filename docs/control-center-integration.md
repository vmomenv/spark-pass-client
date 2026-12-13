# GXDE 控制中心 Cloud Sync 联调记录

日期：2026-12-12
环境：GXDE（x11）、`gxde-control-center 6.1.20`、真实会话总线、真实 Spark Pass 与同步服务端。

## 安装

```bash
cd <workspace>/spark-pass-deepin-client
go build ./daemon/...
sudo daemon/scripts/install-dev.sh
systemctl --user daemon-reload
systemctl --user enable --now spark-pass-deepin-sync.service
```

门控路径：

```text
/usr/lib/deepin-deepinid-daemon/deepin-deepinid-daemon
```

控制中心启动时检查该文件；安装后 Cloud Sync 入口可见。

## D-Bus 验证

```bash
gdbus call --session --dest com.deepin.sync.Daemon \
  --object-path /com/deepin/sync/Daemon \
  --method com.deepin.sync.Daemon.SwitcherDump
```

返回：

```json
{"appearance":true,"audio":true,"background":true,"dock":true,"enabled":false,"launcher":true,"network":true,"peripherals":true,"power":true,"screen_edge":true,"screensaver":true,"updater":true}
```

## 真实控制中心结果

截图（本机）：

- `/tmp/cc-final-login.png`：Cloud Sync 显示已登录用户 `example`
- `/tmp/cc-lastsync2.png`：显示“上次同步时间：2026-12-12 20:25”，自动同步开关开启，全部模块开关显示为开启

实测步骤：

1. 启动 `gxde-control-center`。
2. 打开“云同步”。
3. 点击“登录”。
4. 在浏览器完成 Spark Pass OIDC 授权。
5. 控制中心显示用户名。
6. 开启自动同步后，`State` 从 `100` 变为 `200`，`LastSyncTime` 更新。
7. 11 个模块全部同步到服务端。

## 已知问题

控制中心进程如果在守护进程重启前已经建立 D-Bus 代理，模块开关的实时刷新可能滞后；重启控制中心后恢复正常。属性读取与同步状态不受影响。

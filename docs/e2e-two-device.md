# 双设备同步验证（含 Wi‑Fi）

日期：2026-12-12
环境：真实 Spark Pass、真实同步服务端、真实 PostgreSQL、真实 GXDE D-Bus 模块。

## 验证内容

用两个独立的同步状态目录模拟设备 A 与设备 B：

1. 设备 A 首次同步，上传本地模块。
2. 修改 `launcher.fullscreen` 并再次同步，服务端 revision 增加。
3. 把本机设置恢复为旧值，模拟新设备的默认配置。
4. 设备 B 使用一次性恢复码注册（`POST /v1/devices` + `X-Recovery-Code`）。
5. 设备 B 首次同步时先拉取远端配置并写入 DDE，而不是上传本地默认值。

## 实测输出

```text
original {"version":"1.0","display_mode":"category","fullscreen":false}
A initial {200 success}
A upload {200 success}
B sync {200 success}
restored {"version":"1.0","display_mode":"category","fullscreen":true}
B restore {200 success}
E2E OK
```

设备 B 成功恢复为设备 A 的 `fullscreen:true`，说明新设备会先采用远端配置。

## Wi‑Fi

同一套 `network` 模块已在阶段 1 用真实 Token 验证：

- 写入真实 Wi‑Fi PSK；
- 服务端数据库密文不包含 SSID 或 PSK 明文；
- 读取后解密成功。

新设备首次同步会通过 `com.deepin.sync.Config.Set` 把 `network` 配置写回
DDE/NetworkManager，从而恢复个人 Wi‑Fi 密码。

## 清理

测试设备通过 `DELETE /v1/devices/:id` 撤销，测试后本地与远端恢复原值。

# node

## udp-uplink-relay

xhttp packet-up 单向 UDP 上行中继。公开标签 `udp-uplink-relay-v1`（二进制对应 flutter 仓库的 `udp-uplink-relay-v2`）。在服务器上执行：

```bash
curl -fsSL https://raw.githubusercontent.com/chongtou-ai/node/udp-uplink-relay-v1/udp-uplink-relay/install.sh | sudo bash -s -- \
  --udp-listen 上行IP:443 \
  --ack-listen 回程IP:8444 \
  --xhttp-host 节点Host \
  --local-port 8081
```

安装文件在 `udp-uplink-relay/`。`--local-port` 是本机 xhttp 入站端口，默认 `127.0.0.1:8081`。也可以用 `--target HOST:PORT`。

同一台机器上要按端口分开转发时，用 `--name` 各装一个实例。名字只包含字母、数字、`.`、`_`、`-`。每个名字有自己的配置、密钥和服务，UDP 端口和 ACK 端口不能重复：

```bash
curl -fsSL https://raw.githubusercontent.com/chongtou-ai/node/cursor/udp-uplink-relay-dbda/udp-uplink-relay/install.sh | sudo bash -s -- \
  --name hk-a \
  --udp-listen 0.0.0.0:10030 \
  --ack-listen 0.0.0.0:8444 \
  --xhttp-host 节点Host \
  --target 127.0.0.1:8001
```

再装一个就换名字和端口。服务名是 `udp-uplink-relay@hk-a`，日志是 `journalctl -u udp-uplink-relay@hk-a -f`。不写 `--name` 时仍安装原来的单个 `udp-uplink-relay`。

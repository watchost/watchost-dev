# watchost

在 Windows 10/11 x64 上将当前用户的桌面文件单向同步到 AWS S3 或兼容 S3 的对象存储。程序保留相对目录结构，跳过内容相同的文件。本地删除文件后，已有的云端对象继续保留。

## 图形界面

双击 `watchost.exe`。填入目标桶和对象前缀，使用兼容 S3 的服务时再填写 S3 端点、区域及服务要求的寻址方式。源目录留空时同步当前用户桌面，也可以点击「浏览」选择其他文件夹。

可以直接填写 Access Key ID 和 Secret Access Key，或留空使用 AWS 配置及环境凭证。点击「开始同步」后可以取消同步，结束时显示上传、未变化、跳过和失败数量。窗口会记住上次填写的目录、目标和 AWS 配置名称，手动填写的密钥只保留在当前窗口。

## 命令行和定时运行

先创建目标桶，并选择一个仅供这台电脑使用的前缀。在 PowerShell 里执行以下命令。示例假设已配置 `desktop-backup` AWS 凭证配置。

```powershell
$env:AWS_PROFILE = 'desktop-backup'
.\watchost-cli.exe sync --bucket my-backups --prefix desktop/pc01 --region us-east-1
```

使用自定义 S3 端点时，添加 `--endpoint https://s3.example.com`。如果服务要求路径式寻址，再添加 `--path-style`。初次试用可以加 `--source 'C:\BackupTest'`，将上传范围限定为测试目录。

如需定时运行，在 Windows 任务计划程序里以桌面所属的 Windows 账户运行 `watchost-cli.exe`，将 `sync` 和其余参数填入参数栏。定时任务从该账户的 AWS 配置读取凭证和区域。若之前为任务配置的是 `watchost.exe`，将程序路径更新为 `watchost-cli.exe`。将重叠任务的处理设为“请勿启动新实例”。

## 获取程序

GitHub Releases 提供 Windows x64 压缩包。解压后双击 `watchost.exe` 打开图形界面，命令行使用 `watchost-cli.exe`。[下载最新版本](https://github.com/watchost/watchost-dev/releases/latest)

也可以用 Go 1.26.1 或更新版本，在 Windows x64 上从源码构建。

```powershell
go build -trimpath -tags gui -ldflags '-H=windowsgui' -o watchost.exe ./cmd/watchost
go build -trimpath -o watchost-cli.exe ./cmd/watchost
```

[同步规则、S3 权限和验收用例](docs/development.md)

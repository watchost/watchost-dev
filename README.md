# watchost

在 Windows 10/11 x64 上将当前用户的桌面文件单向同步到 AWS S3 或兼容 S3 的对象存储。程序保留相对目录结构，跳过内容相同的文件。本地删除文件后，已有的云端对象继续保留。

## 使用方法

先创建目标桶，并选择一个仅供这台电脑使用的前缀。在 PowerShell 里执行以下命令。示例假设已配置 `desktop-backup` AWS 凭证配置。

```powershell
$env:AWS_PROFILE = 'desktop-backup'
.\watchost.exe sync --bucket my-backups --prefix desktop/pc01 --region us-east-1
```

使用自定义 S3 端点时，添加 `--endpoint https://s3.example.com`。如果服务要求路径式寻址，再添加 `--path-style`。初次试用可以加 `--source 'C:\BackupTest'`，将上传范围限定为测试目录。

如需定时运行，在 Windows 任务计划程序里以桌面所属的 Windows 账户运行该程序，将 `sync` 和其余参数填入参数栏。定时任务从该账户的 AWS 配置读取凭证和区域；把配置写在 PowerShell 会话里只对该会话生效。将重叠任务的处理设为“请勿启动新实例”。

## 获取程序

GitHub Actions 的 **Windows build** 每次测试通过后会上传 `watchost-windows-amd64` 构建产物，解压后得到 `watchost.exe`。也可以用 Go 1.26.1 或更新版本，在 Windows x64 上从源码构建。

```powershell
go build -trimpath -o watchost.exe .
```

[同步规则、S3 权限和验收用例](docs/development.md)

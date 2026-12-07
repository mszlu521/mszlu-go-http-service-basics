# 参考实现的构建与运行

本文用于读完课程后运行 GitHub 中的最终代码。课程操作步骤以网站正文为准，本文不是学习入口，也不要求读者先下载或复制源码。

环境：Go 1.23.1 或更高版本。课程作者实际运行 Go 1.25.7。项目仅使用标准库。

## 检查参考代码

在仓库根目录运行：

```text
go version
go mod verify
go test -count=1 ./...
go vet ./...
```

## 启动服务

Windows PowerShell：

```powershell
go build -o task-service.exe .
.\task-service.exe -port 8080
```

Linux / macOS（bash 或 zsh）：

```sh
go build -o task-service .
./task-service -port 8080
```

服务只监听 `127.0.0.1:8080`。另开终端后可用浏览器访问 `http://127.0.0.1:8080/health`；结束进程时回到服务终端按 Ctrl+C。

该程序把任务保存在进程内存中。进程退出后，运行期间新建或修改的任务不会保留；带启动快照时，重启会重新读取原快照。

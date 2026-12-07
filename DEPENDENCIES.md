# 来源与依赖

课程正文、Go 源码、测试和合成练习数据由本站编写。本文列出 Go 工具链及标准库的来源，便于读者查阅适用许可与官方说明。

模块仅使用 Go 标准库，无第三方 Go 模块。`go list -m all` 应仅列出本模块，`go mod verify` 无第三方模块可校验。`go.mod` 声明最低 Go 1.23.1；本课程在 Go 1.25.7 下运行。

Go 工具链由学习者自行安装，不捆绑入课程 ZIP。Go 使用 BSD 3-Clause 许可，官方许可见 https://go.dev/LICENSE ，工具链安装目录的 LICENSE 为随附文本。本文只作来源说明，不将 Go 官方文档当成本课程原创。

机制参考 Go 1.25.7 标准库的 net/http、encoding/json、net/http/httptest、sync、os/signal 文档及工具链实现。严格字段、重复键和 Unicode 拒绝由本课程在标准库之上实现；encoding/json 本身不提供这些输入契约。

样例都是合成数据，程序只访问本机回环地址，不调用模型、支付、用户数据库或外部 API。

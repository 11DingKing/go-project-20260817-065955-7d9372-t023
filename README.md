# 馆藏数字资产归档核验工具

数字美术馆上线前的馆藏数字资产归档核验工具。以归档清单为输入，逐批扫描影像目录，
核对文件名、分辨率、格式与完整性，并对照艺术家与会员资料校验作者、作品名、年份、展次等必填字段；
对命名不规范、重复作品、跨展次同名、资料缺失等情况单独标记，未通过项隔离至异常目录。
支持批次指定、校验阈值、重试次数、输出目录等运行参数，预演模式、幂等执行、失败重试、断点续跑与审计记录。

## 用途

- 输入：归档清单 `manifest.csv`（影像资产）、艺术家资料 `artists.csv`、会员学术资料 `members.csv`、影像目录。
- 处理：逐批扫描影像目录 → 核对文件名/分辨率/格式/完整性 → 对照资料校验必填字段 → 标记异常 → 隔离失败项。
- 输出：归档报告 `report-<runID>.json`、异常清单 `exceptions-<runID>.csv`、断点文件 `checkpoint.json`、审计日志 `audit.jsonl`，异常文件隔离至 `exceptions/<batch>/`。

## 项目结构

```
cmd/archiver/        CLI 入口
internal/config/     配置加载与校验
internal/manifest/   清单与资料加载
internal/scan/       影像目录扫描与完整性检测
internal/checker/    字段与跨资料核验、重复/跨展次检测
internal/report/     报告与异常清单输出、异常隔离
internal/state/      断点续跑与审计记录
internal/runner/     批次编排、重试、幂等、取消
```

## 启动方式

```bash
# 使用配置文件
go run ./cmd/archiver -config config.json

# 预演模式（只读，不写报告/隔离/断点）
go run ./cmd/archiver -config config.json -dry-run

# 仅核验指定批次
go run ./cmd/archiver -config config.json -batch B01

# 覆盖阈值与重试
go run ./cmd/archiver -config config.json -retry 5 -min-width 1920 -min-height 1080
```

### 主要命令/参数

| 参数         | 说明                                   |
| ------------ | -------------------------------------- |
| `-config`    | JSON 配置文件路径（默认 `config.json`） |
| `-batch`     | 仅处理指定批次                          |
| `-dry-run`   | 预演模式，不写入任何文件                |
| `-retry`     | 覆盖失败批次重试次数（0=使用配置）       |
| `-output`    | 覆盖输出目录（含 exceptions/、state/）   |
| `-min-width` | 覆盖最小宽度阈值                        |
| `-min-height`| 覆盖最小高度阈值                        |

### 输入格式

`manifest.csv` 列：`asset_id,filename,batch,artist_id,artist_name,work_title,year,
exhibition_session,expected_width,expected_height,format,expected_checksum,member_id`

`artists.csv` 列：`artist_id,name,birth_year,member,exhibition_sessions`（展次用 `|` 分隔）

`members.csv` 列：`member_id,name,artist_id,title,year`

### 幂等与失败恢复

- 已完成批次在再次运行时自动跳过（增量跳过）。
- 失败批次按重试次数自动重试，重试耗尽后标记为失败并继续其余批次（部分失败汇总）。
- 中断后再次运行可从断点续跑（`running`/`pending` 状态的批次会被重新处理）。
- 每次运行追加审计事件到 `audit.jsonl` 以备复核。

## 测试方法

```bash
go test -timeout=120s -count=1 ./...
```

测试覆盖：正常路径、错误路径、状态迁移、取消/并发、失败恢复，全部基于本地临时目录，不依赖外部服务。

## Docker

```bash
# 构建（支持 amd64 与 arm64）
docker build --platform linux/amd64 -t archiver:1.26 .
docker build --platform linux/arm64 -t archiver:1.26 .

# 多架构构建
docker buildx build --platform linux/amd64,linux/arm64 -t archiver:1.26 .

# 运行：挂载清单、影像目录与输出目录
docker run --rm \
  -v "$(pwd)/data:/data:ro" \
  -v "$(pwd)/output:/output" \
  archiver:1.26 -config /data/config.json

# 预演模式
docker run --rm \
  -v "$(pwd)/data:/data:ro" \
  archiver:1.26 -config /data/config.json -dry-run
```

镜像为静态编译的二进制，最终镜像只保留运行文件，`ENTRYPOINT` 为 `archiver`。

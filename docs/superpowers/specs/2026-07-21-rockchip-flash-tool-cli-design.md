# rockchip-flash-tool-cli 设计文档

- 日期:2026-07-21
- 状态:待评审(brainstorming 产出)
- 参考实现:`evtest-hash/rockchip-flash-tool`(GUI 版,仅作规格参考,不作依赖)

## 1. 目标

一个 **macOS 命令行烧录工具**,把 Rockchip 烧录的复杂度对操作员完全隐藏:
不区分镜像格式、不区分设备模式、不用手动找 loader。操作员只需:

```
rockchip-flash-tool-cli <镜像路径>
```

工具自动完成:识别设备与芯片 → 识别镜像 → (必要时)下载 loader → 烧录 → 复位 → 打印 **PASS/FAIL**。

## 2. 范围

- **平台**:仅 macOS(Intel + Apple Silicon,universal2)。Windows/Linux 不在本期范围。
- **主力芯片**:RK3566(AZ05/AZ07),已三来源互证、最高置信。
- **芯片覆盖**:与参考仓库一致(RK/RV 全系列的自动识别),但**自动下载 loader 仅限高置信 PID**(见 §7)。
- **并发**:一次一块板。
- **实现语言**:Go,编译为单一自包含二进制。

## 3. 非目标

- 不做 GUI。
- 不做批量/多设备并行(架构预留,不实现)。
- 不做 deep readback 校验(提供 `--deep-verify` 开关,默认关闭)。
- 不自行实现 rockusb 协议——真正烧录始终委托 Rockchip 官方 `upgrade_tool` 二进制。

## 4. 架构

Go 单二进制,`go:embed` 内嵌资源,运行时释放到临时目录后调用:

```
rockchip-flash-tool-cli/
  main.go              # CLI 入口:参数解析、编排、PASS/FAIL、退出码
  internal/
    device/            # LD 输出解析 → DeviceInfo{pid, mode}
    chipdb/            # PID → {芯片名, loader前缀, 置信度} 单一合并表(§7)
    image/             # 镜像格式判定(仅区分:是否 RK 格式)
    loader/            # 在内嵌 rkbin 里按芯片+版本挑 loader
    tool/              # upgrade_tool 封装:LD/DB/UF/WL/RD,pty 实时进度,退出码判定
    resource/          # go:embed 资源释放到临时目录 + 清理
  assets/
    upgrade_tool       # 内嵌:官方 darwin universal2 二进制(来源见 §11 待定项)
    rkbin/             # 内嵌:loader 库
  docs/
```

设计要点:
- **只移植逻辑,丢弃 GUI**。参考仓库的 `main_window.py`/`styles.py`/Qt 全不要。
- **删除 Windows 相关复杂度**:参考仓库 `upgrade_tool.py` 里的 ConPTY/PowerShell 中继/winpty/驱动安装全不移植;macOS 走 pty 即可。
- 每个 internal 包职责单一、可独立单测。

## 5. CLI 行为

**调用**:`rockchip-flash-tool-cli <镜像路径> [选项]`

**全自动流程**:
```
1. LD 扫设备        无设备 → 退出码 2("请让板子进入 Loader/Maskrom 模式并插好 USB")
2. PID → 芯片        认不出/低置信 → 见 §7 的 fail-safe
3. 识别镜像格式       仅判"是否 RK 格式"
4. 决定要不要先下 loader(§6)
5. 烧录(UF 或 WL 0)  失败 → 退出码 6
6. RAW 镜像烧完 RD 复位
7. (可选)--deep-verify 回读校验  不过 → 退出码 7
8. 打印 ===== PASS ===== / ===== FAIL: <原因> =====,退出码 0 / 非0
```

**退出码**(供上层 MES/脚本对接):
| 码 | 含义 |
|---|---|
| 0 | 成功 |
| 1 | 内部异常 |
| 2 | 无设备 / 无法识别芯片 |
| 3 | 镜像不存在或不可读 |
| 4 | 镜像格式不支持 |
| 5 | 需要 loader 但无法确定/找不到(fail-safe) |
| 6 | 烧录失败 |
| 7 | 回读校验不通过 |

**可选参数**(默认全不用,产线保持极简):
- `--chip RK3566`:强制芯片,跳过自动识别(用于低置信 PID 或无 PID 的芯片)
- `--loader <path>`:强制指定 loader 文件
- `--tool <path>`:使用外部可信 upgrade_tool
- `--deep-verify`:烧后回读哈希比对(拉长节拍,默认关)
- `--json`:机器可读输出
- `-v`:详细日志
- `--timeout <sec>`:UF/WL 超时(默认 1200)

**防呆**:
- 绝不向操作员吐出错误堆栈,只给中文可读信息 + 下一步动作;完整细节写日志文件。
- Gatekeeper 处理见 §11。

## 6. 烧录逻辑(语言无关规格)

只用 5 条 `upgrade_tool` 原生命令:`LD` / `DB <loader>` / `UF <img>` / `WL 0 <img>` / `RD`。

核心决策仅 2 个:

**决策一:镜像走 UF 还是 WL**(读镜像头 4KB 魔数)
| 头部 | 判定 | 命令 |
|---|---|---|
| 偏移0 = `RKFW` 或 `RKAF` | RK 格式 | `UF` |
| 其它一律 | 非 RK(裸镜像) | `WL 0` |

> 注:按需求确认,**只区分"是否 RK 格式"**。非 RK 一律当裸镜像走 `WL 0`,不再细分 GPT/MBR/UNKNOWN,也不做"UF 失败再退 WL"的盲试。

**决策二:要不要先下 loader**(仅 maskrom + 非 RK 镜像时需要)
```
if 镜像是 RK 格式:
      直接 UF —— update.img 内含 loader,即便 maskrom 也无需单独下
elif 设备处于 maskrom 模式:
      先 DB 一个匹配的 loader(§7/§9),再 WL 0
else (loader 模式 + 裸镜像):
      直接 WL 0
```

**RK3566 主路径**(与 `wl_live_trace.txt` 实测一致):maskrom → `DB rk356x_spl_loader_v1.23.114.bin`(输出 `Download boot ok.`,exit 0)→ `WL 0 <raw.img>`(进度 1%→100%,exit 0)→ `RD`。

## 7. PID → loader 合并表(已交叉验证)

参考仓库有**两张彼此独立、且不一致**的表:检测用 `_PID_TO_CHIP`、找 loader 用 `_BUILTIN_CHIPS`。本工具**合并为一张** `PID → {芯片名, loader前缀, 置信度}`,并遵守:

> **Fail-safe 规则:只有"高置信"PID 才自动下载 loader。冲突或查不到的 PID,工具不猜 loader,直接报错(退出码 5)并提示用 `--chip`/`--loader` 显式指定。** 因为 maskrom 下 loader 认错芯片 = 下错 loader = 可能损坏设备。

置信度依据(交叉来源:参考仓库 `_PID_TO_CHIP`、xboot/xrock `rock.c` 与 `99-xrock.rules`、the-sz.com USB ID 库、**RK3588 SDK 内 u-boot defconfig**(kevin.zhuang@192.168.202.154:`rk7-github-validate-20260402/rk3588`)、实测 lsusb 报告):

> **重要辨析(源自 SDK):**
> - **maskrom PID(BootROM 固化)≠ loader PID(u-boot `CONFIG_USB_GADGET_PRODUCT_NUM`)**。SDK 里 `rk3562/rk3528/rk3588_defconfig` 的 loader PID **全是 0x350a**——即**进入 loader 模式后整个 RK35xx 家族 PID 无法区分芯片**。只有 **maskrom 模式**各芯片 PID 才有区分度。本工具需要 loader 仅在 maskrom+裸镜像时,恰好落在 maskrom 有区分度的场景。
> - Rockchip 自家工具靠 **芯片 TAG(ReadChipInfo)** 识别芯片,不靠 maskrom PID(SDK `external/rkupdate/RKDevice.cpp` 证据)。这解释了为何 PID 对新芯片天生粗糙——更佐证 fail-safe。

### 高置信(自动下 loader)
| PID | 芯片 | rkbin loader 前缀 | 依据 |
|---|---|---|---|
| 0x350A | RK3566/RK3568 | `rk356x_spl_loader` | 仓库+xrock+web+**SDK `rk3568_defconfig`**(4 来源,铁) |
| 0x350B | RK3588(含 3582/3583) | `rk3588_spl_loader` | 仓库+xrock |
| 0x350E | RK3576 | `rk3576_spl_loader` | 仓库+xrock+**SDK `rk3576_defconfig`** |
| 0x350F | RK3506 | `rk3506_spl_loader` | 仓库+xrock+**SDK `rk3506_defconfig`** |
| 0x350D | RK3562 | `rk3562_spl_loader` | **xrock**(用户拍板采纳;非真板实证) |
| 0x350C | RK3528 | `rk3528_spl_loader` | **排除法**(xrock 未列 RK3528;非真板实证) |
| 0x330C | RK3399 | `rk3399_loader` | 仓库+xrock+the-sz |
| 0x330A | RK3368 | `rk3368_loader` | 仓库+xrock+the-sz |
| 0x330E | RK3308 | `rk3308_loader` | xrock |
| 0x330D | RK3326 / PX30(共用 PID)| `rk3326_loader` / `px30_loader` | 仓库(RK3326)+xrock(PX30) |
| 0x320C | RK3328 | `rk3328_loader` | 仓库+xrock+the-sz |
| 0x320B | RK3228/RK3229 | `rk322x_loader` | 仓库+xrock+the-sz |
| 0x320A | RK3288 | `rk3288_loader` | 仓库+xrock+the-sz |
| 0x310D | RK3126 | `rk3126_loader` | 仓库+the-sz |
| 0x310C | RK3128 | `rk3128_loader` | 仓库+xrock+the-sz |
| 0x310B | RK3188 | `rk3188_loader` | 仓库+xrock+the-sz |
| 0x301A | RK3036 | `rk3036_loader` | 仓库+xrock+the-sz |
| 0x180A | RK1808 | `rk1808_loader` | 仓库+xrock |

### 中置信(可检测;loader 缺失或名不一致,谨慎)
| PID | 芯片 | 说明 |
|---|---|---|
| 0x330B | RK3366 | 仅参考仓库一处;rkbin 有 `rk3366_loader` |
| 0x310A | RK3066B | 仓库+the-sz;rkbin 无专用 loader |
| 0x300A | RK3066 | 三来源;但 **rkbin 里无 rk3066 loader**(死引用,剔除自动下载) |
| 0x300B | RK3168 | 三来源;rkbin 无 loader |

### RV11xx 家族(可检测,但 loader 不可靠 PID 自动选,必须 `--chip`)
| maskrom PID | loader PID(SDK) | 说明 |
|---|---|---|
| 0x110C | RV1126=0x110B / RV1106=0x110C | **RV1126 与 RV1106 在 maskrom 都报 0x110C,PID 无法区分**(RV1106 实测 Luckfox=2207:110c;RV1126 实测亦 2207:110c)。loader 模式才靠 SDK defconfig 区分(1126→110b、1106→110c) |
| 0x110B | RV1109 | 仓库+u-boot;与上族易混 |

> 结论:0x110C 只能判定"RV11xx 家族",**不能自动在 `rv1126_spl_loader` / `rv1106_download` 间选**,必须 `--chip`。

### RK3562 / RK3528(已按 xrock 采纳,标注为推断)
用户拍板采纳 xrock 的说法,这两颗纳入自动识别表(见上高置信表),但**确定度低于实证芯片**,理由记录如下:
- **0x350D = RK3562**:xrock `rock.c` + `99-xrock.rules` 两处自洽,用户信任采纳。
- **0x350C = RK3528**:排除法——已铁定 0x350A/0x350B/0x350E/0x350F,`rockusb.inf` 证实 0x350C/0x350D 均为真实下载 PID,RK35xx 中仅剩 RK3562/RK3528 未配且都有 loader ⇒ 0x350D 归 RK3562 后,0x350C 归 RK3528。**xrock 未列 RK3528,此条纯推断。**

> **查证中避开的两个陷阱**(留档):
> - `DriverAssitant_v5.13/rockusb.inf` 把整个 VID_2207 PID 空间(含 0x350C/0x350D)**全绑同一字符串 "Rockusb Device"**,不含芯片名——官方驱动不做 PID→芯片映射。
> - Radxa E20C(RK3528)官方文档 `lsusb` 显示 `2207:350b`,但该示例在多个不同芯片页面(含 RK3588 板)重复出现,**系模板复制,不可信**。
>
> 真板实证途径(现无板):RK3562/RK3528 maskrom 下 `lsusb | grep 2207` 或 `upgrade_tool LD`,可将推断升级为实证。

### 有 loader 但无已知 maskrom PID(仅 `--chip` 可用)
`RK3358` `RK3032` `RK3399PRO`(≈0x330C)`RK3368H`(≈0x330A)`PX5`(≈RK3368)`PX3SE` `RK3128X` `RV1103B` `RKNPU_LION`。
这些 rkbin 里有 loader,但两表与公开来源都无独立 maskrom PID。部分与同族共用 PID(已注明),其余仅支持显式 `--chip`。

## 8. 成功判定

**统一以 `upgrade_tool` 退出码为唯一判据**:`DB`/`UF`/`WL`/`RD` 均为原生命令,支持状态返回,`exit==0` 即成功。

> **IDA 反编译实证(darwin v2.13 arm64)**:`start()`(main)中 `if (dispatch(argc,argv)) v3=0; else v3=255; return v3;`——各 handler(UF `sub_100010578`、DB `sub_1000167D8`、WL `sub_100015514`)返回布尔(1成功/0失败),main 映射为 **退出码 `0`=成功 / `255`=失败**。故"只认退出码"完全成立,失败必为非零。附带证实:命令 `strcasecmp` **大小写不敏感**;成功串 DB=`Download boot ok.`、UF=`Upgrade firmware ok.`、WL 到 `(100%)` 无 OK 串、失败 `Write LBA failed!`;进度 `Write LBA from file (%d%%)`/`(%lld%%)` 带 `\x1b[..A`/`\x1b[2K` ANSI 控制。

- 修正参考仓库的 bug:原实现用 `关键字命中 OR 退出码0`,非0失败但输出恰含 "success" 子串会被误判成功。**去掉该 OR,只认退出码**。
- 关键字与进度百分比降级为纯展示/日志(`wl_live_trace.txt` 证实 WL 成功结尾并无 "OK" 字样,exit 0 才是可靠信号)。
- 防御性告警(不改判定):若"退出码0但全程0%进度"这种反常出现,写日志提示工程师。

## 9. loader 版本挑选

修正参考仓库 `chip_db.py` 的字典序 `sorted()[-1]` bug(`v1.9` 会排到 `v1.23` 之后选错)。
改为:按精确前缀过滤候选(避免 `rk322x_loader` 误伤 `rk322x_loader_at`),解析结尾 `v(\d+)\.(\d+)\.(\d+)` 转元组比较取最高版本。

## 10. 错误处理与防呆

- 分类退出码见 §5。
- 操作员只见中文单行结论 + 下一步;`-v` 或日志文件供工程师看细节。
- 任何"需要 loader 但无法确定芯片/找不到 loader"→ 退出码 5,明确指引 `--chip`/`--loader`,绝不盲下。

## 11. 打包(macOS)

- `go build` 交叉编译 universal2(amd64 + arm64,`lipo` 合并或 `CGO_ENABLED=0` 双架构合并)。
- `go:embed` 内嵌 `assets/upgrade_tool` + `assets/rkbin/`,首次运行释放到临时目录(带清理)。
- **upgrade_tool 来源已定**:采用 `evtest-hash/rockchip-flash-tool` 的 `tools/darwin/upgrade_tool`(v2.13, 2022, universal2)。该仓库为本项目负责人自有,二进制可信;RAW→WL 流程已由 `wl_live_trace.txt` 实测通过。rkbin loader 库同样取自该仓库。
- **Gatekeeper/quarantine**:内嵌的 upgrade_tool 与主二进制首次运行会被拦。方案:发布前对二者 `codesign -s -`(ad-hoc 签名),并在 README 附 `xattr -dr com.apple.quarantine <二进制>` 作兜底说明。
- 分发物 = 单个可执行文件。

### 已定
- **upgrade_tool + rkbin 来源**:`evtest-hash/rockchip-flash-tool` 的 `tools/darwin` 与 `rkbin/`(自有仓库,可信)。macOS 版 v2.13 对 RAW→WL 流程已实测可用,本期直接采用。

### 待定项(需你拍板/提供)
1. RK3562(0x350D)/RK3528(0x350C):已按 xrock 采纳进自动识别表,但**属推断非实证**(详见 §7)。拿到真板后 `lsusb`/`upgrade_tool LD` 一眼即可升级为实证。不阻塞本期。

## 12. 测试

- **单测**:镜像格式判定(RKFW/RKAF/其它)、LD 输出解析、PID→芯片映射、loader 版本挑选(构造多版本文件名)、退出码判定(用 `wl_live_trace.txt` 等真实输出片段做夹具)。
- **mock upgrade_tool**:一个假二进制按参数打印预置输出并返回预设退出码,让主流程可在 CI 无硬件跑通。
- **硬件冒烟**:一块 RK3566 真板,跑通 maskrom+DB+WL+RD 全链路;若有 RK 格式镜像,补测一次 UF 校准。

## 13. 来源

- 参考仓库 `evtest-hash/rockchip-flash-tool`(`flasher.py`/`upgrade_tool.py`/`chip_db.py`/`image_format.py`,及 `tools/wl_live_trace.txt` 实测 trace)
- **RK3588 SDK**(kevin.zhuang@192.168.202.154:`rk7-github-validate-20260402/rk3588`):`u-boot/configs/*_defconfig` 的 `CONFIG_USB_GADGET_PRODUCT_NUM`(loader PID)、`external/rkupdate/RKDevice.cpp`(芯片 TAG 识别)、`rkbin/RKBOOT/*.ini`(loader 合成配置,印证 loader 来源)
- xboot/xrock `rock.c` + `99-xrock.rules`:https://github.com/xboot/xrock
- the-sz.com USB ID 库(VID 0x2207):https://the-sz.com/products/usbid/index.php?v=0x2207
- RV1126 = 2207:110c 实测:Luckfox 论坛 / Rockusb 维基 https://opensource.rock-chips.com/wiki_Rockusb
- u-boot rockchip 文档:https://github.com/u-boot/u-boot/blob/master/doc/board/rockchip/rockchip.rst

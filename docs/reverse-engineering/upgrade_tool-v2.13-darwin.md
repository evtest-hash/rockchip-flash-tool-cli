# upgrade_tool 完整逆向参考(darwin v2.13, arm64)

来源:IDA 反编译 `tools/darwin/upgrade_tool`(universal2 的 arm64 slice,md5 `fbefe24e…`,`revision.txt` = v2.13 revision 2022/08/08)。VID 固定 `0x2207`。本文件是本 CLI 依赖的"底层真相",凡引用地址均指 arm64 slice(基址 `0x100000000`)。

## 1. 进程模型与退出码(权威)

- 入口 `start()`(`0x10001f5b0`)。`argc==1` → 打印 usage(`sub_10000B288`)后 `return 0`(退出码 0)。
- 否则解析 argv、加载 config.ini、调用主命令分发器 `sub_10001CBEC(argc,argv,ctx)`,并:
  ```c
  if (dispatch(...))  v3 = 0;     // 命令 handler 返回真(成功)→ 退出码 0
  else                v3 = 255;   // 返回假(失败)→ 退出码 255 (0xFF)
  return v3;
  ```
- **结论:成功/失败唯一权威信号是进程退出码 `0`=成功 / `255`=失败。** 各 handler 内部返回布尔,main 负责映射。**不要用输出关键字判定成败**(参考 GUI 仓库的 `keyword OR exit0` 是 bug)。
- 命令 token 匹配用 `strcasecmp`(**大小写不敏感**);本 CLI 统一发大写(LD/DB/UF/WL/RD)。

## 2. 启动行为

- 从**二进制所在目录**加载 `config.ini`,命中则打印 `Using <path>\r\n`,否则日志记 `No found config.ini,in the <dir>`。
- 建立日志目录 `<dir>/log/`;`-s|-S <name>` 可指定日志名前缀(`log_<name>_`)。
- 打印 `Upgrade Tool v2.13`。
- 因此:本 CLI 把 upgrade_tool 释放到临时目录时,其同目录的 `config.ini` 会被加载(我们内嵌的 config.ini 基本全注释,等价默认行为)。

## 3. 完整命令表(usage 全文,`sub_10000B288`)

### 信息类
| 命令 | 语法 | 说明 |
|---|---|---|
| `H` | H | Help(打印本表) |
| `V` | V | Version |
| `LG` | LG | Log |

### 升级类(Upgrade Command)
| 命令 | 语法 | 说明 |
|---|---|---|
| `CD` | CD | ChooseDevice |
| `LD` | LD | ListDevice(列设备)|
| `SD` | SD | SwitchDevice |
| `UF` | UF `<Firmware>` `[-noreset]` | UpgradeFirmware(烧 RK 格式固件)|
| `UL` | UL `<Loader>` `[-noreset]` `[FLASH\|EMMC\|SPINOR\|SPINAND]` | UpgradeLoader |
| `DI` | DI `<-p\|-b\|-k\|-s\|-r\|-m\|-u\|-t\|-re image>` | DownloadImage(按分区:-p parameter/-b uboot/-k kernel/-s/-r/-m/-u/-t/-re …)|
| `DB` | DB `<Loader>` | DownloadBoot(maskrom 下载 loader 进 SRAM)|
| `EF` | EF `<Loader\|firmware>` | EraseFlash |
| `PL` | PL | PartitionList |
| `SN` | SN `<serial number>` | WriteSN |
| `RSN` | RSN | ReadSN |
| `RCL` | RCL `<File>` | ReadComLog |
| `GPT` | GPT `<Input Parameter> <Output Gpt>` | CreateGPT |
| `SSD` | SSD | SwitchStorage |

### 专业类(Professional Command)
| 命令 | 语法 | 说明 |
|---|---|---|
| `TD` | TD | TestDevice |
| `RD` | RD `[subcode]` | ResetDevice(复位;subcode 可复位到特定模式)|
| `RP` | RP `[pipe]` | ResetPipe |
| `RCB` | RCB | ReadCapability |
| `RID` | RID | ReadFlashID |
| `RFI` | RFI | ReadFlashInfo |
| `RCI` | RCI | ReadChipInfo |
| `RSM` | RSM | ReadSecureMode |
| `WS` | WS `<BeginSec> <PageSizeK> <PageSpareB> <File>` | WriteSector |
| `RL` | RL `<BeginSec> <SectorLen> [File]` | ReadLBA(回读)|
| `WL` | WL `<BeginSec> [SizeSec] <File>` | WriteLBA(写裸镜像)|
| `EL` | EL `<BeginSec> <EraseCount>` | EraseLBA |
| `EB` | EB `<CS> <BeginBlock> <BlokcLen> [--Force]` | EraseBlock |
| `RUN` | RUN `<uboot_addr> <trust_addr> <boot_addr> <uboot> <trust> <boot>` | RunSystem |

## 4. 本 CLI 用到的 5 条命令 —— 精确行为与输出

### `LD`(ListDevice) — `sub_10000F4D0` / 分发器 `sub_10001CBEC`
- 无设备:`List of rockusb connected\r`(计数 0 分支)。
- 有设备:先 `List of rockusb connected(%d)\r\n`,随后每设备一行,格式串(`0x100043600`)**权威**:
  ```
  DevNo=%d \t Vid=0x%x,Pid=0x%x,LocationID=%x \t Mode=%s \t SerialNo=%s \r\n
  ```
  即 **tab 分隔**、**`Mode=` 前缀恒在**(`%s`=`Maskrom`/`Loader`)、**`SerialNo=` 恒在**(可空)。
  > 本 CLI 的解析正则必须吃 tab + 可选 `Mode=`(见 `internal/device`);早期版本漏了 `(?:Mode=)?` 导致真板返回 0 设备。真板实测行:`DevNo=1\tVid=0x2207,Pid=0x350a,LocationID=211\tMode=Maskrom\tSerialNo=`。

### `DB <Loader>`(DownloadBoot,maskrom) — `sub_1000167D8`
- `Download boot...\r` → 成功 `Download boot ok.\r`(exit 0);失败 `Download boot failed!\r`;`Open loader failed(err=%d),exit download boot!`。

### `UF <Firmware>`(UpgradeFirmware,RK 格式) — `sub_100010578`
- `Loading firmware...\r` → 解析固件头、打印 `Support Type:%s`(芯片 TAG,见 §6)、`FW Ver`、`FW Time`、`Loader ver`、`Loader Time`。
- `Start to upgrade firmware...\r` → 分区逐个下载(`Start to download %s firmware...`,带 `(%d%%)` 进度)。
- 成功:`Upgrade firmware ok.\r`(handler 返回 1)。
- 失败串(handler 返回 0):`Loading firmware failed!`、`Creating Comm Object failed!`、`Creating upgrade step/device/object failed!`、`Failed to get %s update in the firmware`、`Failed to get storage from device`、`Failed to switch storage`、`Loader did not support to switch storage` 等。
- `-noreset`:烧完不自动复位。

### `WL <BeginSec> [SizeSec] <File>`(WriteLBA,裸镜像) — `sub_100015514` 等(按存储分多个变体)
- 本 CLI 用 `WL 0 <img>`:BeginSec=0、省略 SizeSec、File=镜像 → 从 0 扇区整盘写。
- 进度格式:`Write LBA from file ...(%d%%)\r\n` 或 `Write LBA from file (%lld%%)\r\n`,配 `\x1b[1A\x1b[2K`(上移一行+清行)刷新。
- **成功无 "OK" 字样**:写到 `(100%)` 后 handler 返回 → 退出码 0。失败:`Write LBA failed!\r`、`Error:Write LBA failed,0x%x is not align...`、`Write LBA failed, err=%d, can't open file`。
- 写扇区自带校验(revision v2.10「add parity on writing lba」/「modify write sector function for verifying」)。

### `RD [subcode]`(ResetDevice) — `sub_1000176F0`
- `Reset Device Start` → 成功 `Reset Device OK.\r`(exit 0);失败 `Reset Device Fail!\r`。
- 本 CLI 在 raw(WL)烧完调 `RD` 复位;复位失败仅告警,不推翻烧录结果。

## 5. 其它命令的输出锚点(供扩展参考)
- `TD`(TestDevice):`Test device start...\r` → `Test Device... (%d%%)` → 失败 `Test device failed,exit download image!` / `Test device innormal,...`。
- `RID`(ReadFlashID):成功 `Flash ID:%02X %02X %02X %02X %02X \r\n`;失败 `Read flash ID Fail!\r`。
- 通用失败前缀:很多命令失败时打 `<Cmd> quit,Creating comm object failed!`(设备通信对象创建失败,通常是没进下载模式/USB 问题)。

## 6. 芯片识别机制(重要)

- upgrade_tool **不靠 USB maskrom PID 精确识别芯片**;它调 `RKU_ReadChipInfo` 拿设备返回的 **4 字节芯片 TAG**(ASCII),UF 路径里据此打印 `Support Type`。二进制里可见的 TAG:`RK27/RK28/RK281X/RK29/RK292X/RK30/RK30B/RK31/RK32/RKNANO/RKCROWN/RKCAYMAN/RKPANDA/RKSMART` 等(这份 v2.13 是老家族表)。
- 相关日志:`Check Chip Start/Success/Fail`、`ERROR:CheckChip-->Chip is not match,firmware(0x%x),device(0x%x)`、`Error:RKU_ReadChipInfo failed,device not support`。
- **推论(对本 CLI 的意义)**:USB PID 层只到"是个 Rockusb 设备"的粒度;loader 模式下整个 RK35xx 家族甚至共用一个通用 gadget PID。所以按 maskrom PID 自动选 loader 天生粗糙——这正是本 CLI 采用 fail-safe(歧义 PID 不自动、改 `--chip`)的底层依据。

## 7. 输出/进度约定(解析注意)
- 行尾多为 `\r`(单独)或 `\r\n`;进度行用 `\x1b[1A`(上移)+`\x1b[2K`(清行)+`\r` 原地刷新。
- 百分比统一 `(%d%%)` / `(%lld%%)` → 正则 `\((\d+)%\)` 可覆盖。
- 彩色错误用 `\x1b[30;41m ... \x1b[37;40m`(红底)。
- 本 CLI 在 `internal/tool` 用 pty 运行以拿到实时进度,并清洗 ANSI。

## 8. config.ini 选项(来自随附 config.ini;多为默认关闭)
`lba_parity` · `rb_check_off` · `nor_single_idb` · `log_off` · `stdout_buffer_off`(关它可实时输出进度,不缓冲)· `force_data_band` · `log_dir` · `usb3_transfer_on` · `use_serial_transfer_on` · `use_serial_baudrate`。本 CLI 内嵌的 config.ini 基本全注释 = 默认行为。

## 9. 对本 CLI 的映射小结
| 本 CLI 动作 | upgrade_tool 命令 | 判成功 |
|---|---|---|
| 列设备/识别 | `LD` | 解析设备行(§4)|
| maskrom 下 loader | `DB <loader>` | 退出码 0 |
| 烧 RK 固件 | `UF <img>` | 退出码 0 |
| 烧裸镜像 | `WL 0 <img>` | 退出码 0(进度到 100%) |
| 复位 | `RD` | 退出码 0(失败仅告警) |

> 未被本 CLI 使用但可考虑的:`RL`(烧后回读校验,支撑 `--deep-verify`)、`RCI`(读芯片信息做二次确认)、`UL`(单独升级 loader)、`EF`/`EL`/`EB`(擦除)、`GPT`/`PL`(分区)。

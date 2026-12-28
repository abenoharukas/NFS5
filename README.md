# NFS5

受《极品飞车：保时捷之旅》（NFS5）启发的程序化驾驶场景合集。仓库按实现清晰划分为两个子目录，并由根目录 [`Makefile`](./Makefile) 统一提供启动与校验入口：

```text
NFS5/
├── Makefile        # 根目录统一启动入口（区分 dev-nsgo / dev-web）
├── nsgo/           # 纯 Go / nsgo-game 原生版（自带 nsgo/Makefile）
├── web/            # Three.js / Vite 浏览器版（自带 web/Makefile 与 package.json）
├── screenshots/    # 场景预览截图
└── ARCH.md         # 路线、树冠着色与美术架构说明
```

## 快速启动

### 1. Go 原生版（[`./nsgo`](./nsgo)）

1:1 复刻全部画面、物理、音效与三段式导播回放——复用同一份 R32 GLB 模型与车牌贴图，包含 `64³` 三维噪声水彩树冠与海面/积云 WGSL 着色器、GPU 实例化树林与花草、`2048×2048` 太阳方向阴影、`pkg/vehicle3d` 悬挂与传动物理、`pkg/sound` 实时 48 kHz 六缸引擎声合成及 `base.Slider` 时间轴。

```bash
# 在仓库根目录启动 Go 原生版：
make dev-nsgo          # 或 make nsgo / make run-nsgo

# 或直接进入 nsgo/ 目录使用其 Makefile：
cd nsgo
make dev               # 启动原生桌面窗口（带热重载可用 make watch）
make test              # 运行单元测试
make build             # 打包至 nsgo/dist/
```

### 2. Web 浏览器版（[`./web`](./web)）

基于 Three.js + Vite 的浏览器实现，包含完整晴天水彩树冠着色、草地、Web Audio 实时六缸引擎声合成与自动剪辑回放。

```bash
# 在仓库根目录启动 Web 版（访问 http://127.0.0.1:8136/）：
make install-web       # 首次安装依赖
make dev-web           # 或 make web / make run-web

# 或直接进入 web/ 目录：
cd web
npm install && npm run dev   #（也支持 make dev / make build / make preview）
```

### 3. 统一测试与清理

```bash
make help              # 查看所有可用命令
make test              # 同时校验 Go 单元测试与 Web 生产构建
make clean             # 清理两端构建产物
```

当前包含首个场景 **Côte d’Azur · 蔚蓝海岸**（8.98 km 海岸计时赛 + 自动观赛 / 精彩回放 + 自动游览），后续将继续添加更多场景。

## 截图预览

| 松林小径（R32 起点） | 货轮海湾 |
| :---: | :---: |
| ![松林小径 R32 起点](./screenshots/r32-start.png) | ![货轮海湾](./screenshots/tour-cargo-ship.png) |

| 渔村码头 | 红岩海岸 |
| :---: | :---: |
| ![渔村码头](./screenshots/tour-village.png) | ![红岩海岸](./screenshots/tour-red-cliffs.png) |

| NSGo 版 · R32 刹车灯与松林树影 | NSGo 版 · 车头特写与圆形日行灯 |
| :---: | :---: |
| ![NSGo R32 刹车灯](./screenshots/nsgo-r32-braking.png) | ![NSGo 车头特写](./screenshots/nsgo-r32-front.png) |

## 当前场景：Côte d’Azur · 蔚蓝海岸

[场景架构、树冠着色与美术参考](./ARCH.md)

按 **B 自动观赛**，R32 会从松林自动驾驶到终点，约 4 分 39 秒冲线，随后自动刹停，全片约 4 分 46 秒。手动驾驶同样在冲线时定格成绩，减速停车不计时。自己开车时按 **P 精彩回放** 看本局已跑的部分。观赛和回放时，V 在自动剪辑、追随、领航、车头特写、侧后特写、俯拍和车内间切换。空格暂停或播放，左右键或播放按钮两侧的按钮可前后跳 5 秒，点击或拖动底部时间轴定位，松手后保持原来的播放或暂停状态，M 静音，Esc 返回。若原本在行驶，按空格继续驾驶。重来、试跑定位或刷新会清除本局回放。

默认进入 R32 单人计时赛。按住 W 或 ↑ 起步加速，S 或 ↓ 刹车，A / D 或左右键转向。V 切换追尾和右舵驾驶舱，M 静音，空格暂停或继续，R 重来。拖动画面可绕车调整追尾角度或在车内转头，双击回正。五挡自动换挡，擦碰路边减速。高速入急弯会自动收油并辅助制动，手动或辅助制动时四个圆形刹车灯亮起。引擎声实时合成。驾驶手感和传动参数按街机玩法调整。

车型使用 [Nissan Skyline R32 GT-R (improved)](https://sketchfab.com/3d-models/nissan-skyline-r32-gt-r-improved-81b21ffb76854051923c5c6425c79d2d)，作者 Dan_man5000，[CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)，资产位于 [nsgo/assets/nissan_r32_gtr_clean.glb](./nsgo/assets/nissan_r32_gtr_clean.glb) 与 [web/assets/nissan_r32_gtr_clean.glb](./web/assets/nissan_r32_gtr_clean.glb)（详见 [web/assets/ATTRIBUTION.md](./web/assets/ATTRIBUTION.md)）。沿用白色涂装、比例与车牌，在驾驶场景中添加仪表、方向盘和车轮动画。

[自动游览](http://127.0.0.1:8136/?tour) 保留原有相机。空格播放或暂停，V 切换视角，方向键移动。拖动环顾，双击复位。进度条按时间定位，两侧箭头跳转路段。页面隐藏时暂停计时。

全程 8.98 公里，连续播放 7 分 30 秒。约 1:35 进入山腰拱廊，[3:25 看到近海货轮](http://127.0.0.1:8136/?tour=205)，3:52 到达渔村码头，4:49 进入花田，6:31 到达灯塔路段。

- route.mjs 定义中心线、海拔和站点。按米采样三维弧长，弯道和村镇减速，归一化至 450 秒。
- coast.js 使用固定种子 993 构造山体、植被、建筑和船只。实例按 200 米区段分组以便视锥裁剪。
- main.js 负责晴天天空、水面、相机和游览控制。

货轮参考[海岸公路截图](https://www.geocities.ws/skwazza/screenie.jpg)中的商船轮廓，出现里程按原创路线的弯道视线安排。参考 [PC 版赛道介绍](https://strategywiki.org/wiki/Need_for_Speed%3A_Porsche_Unleashed/Tracks) 中的落日与渔港主题。[实机录像](https://www.youtube.com/watch?v=sFeEem4P8T0) 可供对照。未使用游戏地图或素材。

开发服务器默认显示试跑定位栏，构建版可用 `?test` 打开。拖动底部进度条或选择路段，车辆会在对应里程靠右停稳，按 W 继续。浏览器本地保存未完成的里程，重新打开后点「继续上次」恢复位置。中途起步单独计时，R 重置到起点并清除记录。

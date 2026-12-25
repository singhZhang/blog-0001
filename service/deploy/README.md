# 发布到线上服务器

博客分三部分：Nginx 提供前端静态文件并把 `/api` 转到本机接口，Go 接口跑在容器里，文章和主题放在 MySQL。接口不对外直接暴露。

```text
浏览器
  │ HTTPS
  ▼
Nginx :443
  ├── /        → /var/www/blog          （web 构建产物）
  └── /api/    → http://127.0.0.1:8080  （blog-service 容器）
                    └── MySQL blog 库
```

下文命令里，前端在仓库的 `web/`，接口镜像在 `service/`，编排文件在 `service/deploy/`。把 `blog.example.com` 换成实际上线域名。

## 1. 服务器上先准备好

需要：Docker、Docker Compose 插件、Nginx、Node.js 20+、可访问的 MySQL，以及已指向本机的域名。

下面命令以 **Ubuntu / Debian** 为例。先统一检查一遍：

```bash
docker --version
docker compose version
nginx -v
node -v
npm -v
```

| 软件 | 已安装的判断 | 期望 |
| --- | --- | --- |
| Docker | `docker --version` 有输出版本 | Engine 能跑（常见 24+） |
| Compose | `docker compose version`（注意是空格，不是 `docker-compose`） | Compose V2 插件 |
| Nginx | `nginx -v` | 任意较新稳定版 |
| Node.js | `node -v` | **v20 或更高**（例如 `v20.x.x`） |

某条命令报 `command not found`，或 Node 低于 20，就按下面安装或升级。

### 1.1 Docker 与 Docker Compose

```bash
# 卸掉发行版自带的旧包（没有也不影响）
sudo apt remove -y docker.io docker-compose docker-compose-v2 docker-doc podman-docker containerd runc 2>/dev/null || true

sudo apt update
sudo apt install -y ca-certificates curl
sudo install -m 0755 -d /etc/apt/keyrings
sudo curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
sudo chmod a+r /etc/apt/keyrings/docker.asc

sudo tee /etc/apt/sources.list.d/docker.sources >/dev/null <<EOF
Types: deb
URIs: https://download.docker.com/linux/ubuntu
Suites: $(. /etc/os-release && echo "${UBUNTU_CODENAME:-$VERSION_CODENAME}")
Components: stable
Architectures: $(dpkg --print-architecture)
Signed-By: /etc/apt/keyrings/docker.asc
EOF

sudo apt update
sudo apt install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin

sudo systemctl enable --now docker
sudo usermod -aG docker "$USER"
```

Debian 把上面仓库里的 `linux/ubuntu` 换成 `linux/debian`，`Suites` 用本机代号即可。装完后重新登录一次，再验证：

```bash
docker --version
docker compose version
docker run --rm hello-world
```

### 1.2 Nginx

```bash
sudo apt update
sudo apt install -y nginx
sudo systemctl enable --now nginx
nginx -v
```

### 1.3 Node.js 20+

构建前端需要 Node.js 20 或更高。系统源里的版本经常偏旧，低于 20 时按发行版安装。

**Ubuntu / Debian（apt）**

```bash
curl -fsSL https://deb.nodesource.com/setup_22.x | sudo -E bash -
sudo apt install -y nodejs
node -v
npm -v
```

**RHEL、CentOS、Rocky、Alma、阿里云 Linux（dnf）**

先看系统源里有没有够新的版本：

```bash
dnf module list nodejs
node -v
```

列表里有 20 或 22，并且准备启用它时：

```bash
sudo dnf module reset nodejs
sudo dnf module enable nodejs:22
sudo dnf install -y nodejs npm
node -v
npm -v
```

没有模块，或装出来仍低于 20，用 NodeSource。官方安装脚本只认 RHEL、CentOS、Rocky、Alma 等发行版；阿里云 Linux 会报 `intended for RPM-based systems`，这时不要换 `yum` 重跑脚本，直接写入软件源。`yum` 和 `dnf` 在这类系统上是同一个工具，下面用 `dnf`，没有 `dnf` 时把命令里的 `dnf` 换成 `yum`。

先确认架构是 `x86_64` 还是 `aarch64`：

```bash
uname -m
```

然后把下面的 `x86_64` 换成上一步的输出：

```bash
sudo tee /etc/yum.repos.d/nodesource-nodejs.repo >/dev/null <<'EOF'
[nodesource-nodejs]
name=Node.js Packages for Linux RPM based distros
baseurl=https://rpm.nodesource.com/pub_22.x/nodistro/nodejs/x86_64
enabled=1
gpgcheck=1
gpgkey=https://rpm.nodesource.com/gpgkey/ns-operations-public.key
module_hotfixes=1
EOF

sudo dnf makecache --disablerepo='*' --enablerepo=nodesource-nodejs
sudo dnf install -y nodejs
node -v   # 应显示 v22.x.x；v20 及以上都可以构建前端
npm -v
```

### 1.4 MySQL 与 DNS

- 一台接口容器能够访问的 MySQL。库名用 `blog`。账号需要对这个库有建表、读写权限。库已经存在时不要再执行 `CREATE DATABASE`，部分云数据库会把「库已存在」当成错误
- 域名的 DNS 已经指到这台机器

在 MySQL 里执行 `service/deploy/schema.sql`。服务启动时也会自己建表，手工执行一遍是为了先确认账号权限。

## 2. 把代码放到服务器

```bash
git clone <仓库地址> /opt/blog
cd /opt/blog
```

之后更新代码用 `git pull`。

## 3. 配置接口

```bash
cd /opt/blog/service/deploy
cp .env.example .env
```

按线上环境修改 `.env`，至少改这几项：

| 变量 | 填写 |
| --- | --- |
| `CORS_ALLOWED_ORIGINS` | 站点地址，例如 `https://blog.example.com`。协议、域名、端口要和浏览器地址栏一致，末尾不要加斜杠 |
| `MYSQL_HOST` | MySQL 地址。MySQL 在另一台机器上就填那台机器的地址；在本机且接口跑在容器里时，填宿主机地址，不要填容器里的 `127.0.0.1` |
| `MYSQL_PORT` | 一般是 `3306` |
| `MYSQL_USER` / `MYSQL_PASSWORD` | 数据库账号 |
| `MYSQL_DATABASE` | `blog` |
| `ADMIN_TOKEN` | 后台登录令牌，换成足够长的随机字符串。留空会关闭全部写接口 |
| `BLOG_BIND` | 保持 `127.0.0.1:8080`，只给本机 Nginx 访问 |

`.env` 含密码和令牌，不要提交到仓库。

## 4. 构建并启动接口

```bash
cd /opt/blog/service
docker build -t blog-service:local .

cd deploy
docker compose up -d
docker compose ps
curl -fsS http://127.0.0.1:8080/api/health
```

健康检查应返回 `{"status":"ok"}`。容器内端口固定是 8080，对外只绑定在宿主机的 `127.0.0.1:8080`。开发机上的 `18081` 只用于本地 Vite 代理，不要写进生产配置。

若容器反复重启，看日志：

```bash
docker compose logs --tail=100 blog-service
```

常见原因是 MySQL 地址从容器内不可达，或账号没有权限。库已经存在时，当前版本会直接连上去建表，不会因为 `database exists` 退出。

## 5. 构建前端并放到 Nginx 目录

生产构建使用相对路径 `/api`，由 Nginx 转发，不需要把开发代理 `18081` 写进构建结果。`VITE_SITE_URL` 只影响页面里的规范链接。

```bash
cd /opt/blog/web
npm ci
VITE_SITE_URL=https://blog.example.com npm run build
sudo mkdir -p /var/www/blog
sudo rsync -a --delete dist/ /var/www/blog/
```

`dist/` 里应能看到 `index.html` 和 `favicon.ico`。

## 6. 配置 Nginx

`/var/www/blog` 承接页面，`/api/` 转到本机 8080。前端用的是 History 路由，找不到文件时要回到 `index.html`，否则刷新文章页会 404。

```nginx
server {
    listen 80;
    server_name blog.example.com;
    return 301 https://$host$request_uri;
}

server {
    listen 443 ssl;
    server_name blog.example.com;

    ssl_certificate     /etc/nginx/ssl/blog.example.com.crt;
    ssl_certificate_key /etc/nginx/ssl/blog.example.com.key;

    root /var/www/blog;
    index index.html;

    location /api/ {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }

    location / {
        try_files $uri $uri/ /index.html;
    }
}
```

检查并加载：

```bash
sudo nginx -t && sudo systemctl reload nginx
```

还没有证书时，可以先只保留 80 端口，确认页面和接口都通，再补上 443。证书签发后把 `CORS_ALLOWED_ORIGINS` 改成 `https://` 开头的地址，并按下一节重启接口。

## 7. 验收

在服务器上：

```bash
curl -fsS https://blog.example.com/api/health
curl -fsS https://blog.example.com/api/articles
curl -fsS https://blog.example.com/api/categories
```

在浏览器里：

1. 打开首页，文章列表来自数据库。
2. 打开一篇文章，刷新，地址栏仍是该文章而不是 404。
3. 打开 `/admin`，用 `ADMIN_TOKEN` 登录。
4. 新建一篇草稿或一个测试主题，确认能保存；不需要的话再删掉。

## 8. 以后发新版本

推荐用 GitHub Actions：`service/` 或 `web/` 有代码推送到 `main` 时，会自动发布前端和接口。只改 `web_plugin/` 等其它目录不会触发发布。也可在服务器上手动跑脚本。

### 8.1 GitHub Actions（推荐）

仓库已包含 `.github/workflows/deploy.yml`。首次启用前：

1. 服务器已按上文完成 `git clone`、`.env`、Nginx 和首次手工发布
2. 部署用户能免密执行 `docker`，以及对 `/var/www/blog` 的写入（或免密 `sudo`）
3. 在 GitHub 仓库 **Settings → Secrets and variables → Actions** 中配置：

| Secret | 必填 | 说明 |
| --- | --- | --- |
| `DEPLOY_HOST` | 是 | 服务器主机名或 IP |
| `DEPLOY_USER` | 是 | SSH 用户 |
| `DEPLOY_SSH_KEY` | 是 | 该用户的私钥（整段 PEM） |
| `VITE_SITE_URL` | 是 | 前端构建用的站点地址，如 `https://blog.example.com` |
| `DEPLOY_PATH` | 否 | 服务器仓库路径，默认 `/opt/blog` |
| `DEPLOY_PORT` | 否 | SSH 端口，默认 `22` |
| `DEPLOY_WEB_ROOT` | 否 | 静态文件目录，默认 `/var/www/blog` |
| `BLOG_IMAGE` | 否 | 镜像名，默认 `blog-service:local` |

之后 `service/` 或 `web/` 推送到 `main` 时，Actions 会 SSH 进服务器执行 `service/deploy/deploy.sh all`。只提交插件或文档时不会跑这次发布。

需要只发一端时：打开 Actions → **Deploy** → **Run workflow**，选择 `web` 或 `api`。

### 8.2 服务器上手动发布

两端都发：

```bash
cd /opt/blog/service/deploy
export VITE_SITE_URL=https://blog.example.com
./deploy.sh all
```

只发前端或只发接口：

```bash
./deploy.sh web
./deploy.sh api
```

等价的手工命令（与脚本相同）：

```bash
# 接口
cd /opt/blog
git pull
cd service
docker build -t blog-service:local .
cd deploy
docker compose up -d
curl -fsS http://127.0.0.1:8080/api/health

# 前端
cd /opt/blog
git pull
cd web
npm ci
VITE_SITE_URL=https://blog.example.com npm run build
sudo rsync -a --delete dist/ /var/www/blog/
```

文章和主题保存在 MySQL 里，发版不会覆盖它们。

空库需要初始文章时，在能访问这台 MySQL、并且安装了 Go 的机器上执行：

```bash
cd /opt/blog/service
go run ./cmd/reseed
```

这个命令会先清空 `articles` 和 `categories`，再写入 8 个主题和随代码保存的文章。已经有正式内容的库不要运行它。后台里手工创建的文章不在镜像里，重灌后会丢失。

## 9. 回滚

接口：检出上一版代码，重新构建并启动。

```bash
cd /opt/blog
git checkout <上一版提交>
cd service && docker build -t blog-service:local .
cd deploy && docker compose up -d
```

前端：用上一版重新 `npm run build`，再 `rsync` 到 `/var/www/blog`。

数据库没有随镜像回滚。发版前如果改过表结构，回滚代码前先确认旧程序还能读当前表。

## 10. 排障

| 现象 | 先看 |
| --- | --- |
| 容器起不来 | `docker compose logs --tail=100 blog-service`，多半是 MySQL 地址、账号或库权限 |
| 页面打开但文章一直加载失败 | 浏览器里请求的 `/api/articles` 是否 200；Nginx 是否把 `/api/` 转到 `127.0.0.1:8080` |
| 刷新文章页 404 | Nginx 的 `try_files` 是否回到 `index.html` |
| 后台登录后写文章失败 | `ADMIN_TOKEN` 是否与登录时填写的一致；改 `.env` 后要 `docker compose up -d` 才会生效 |
| 标签图标不更新 | 图标在前端构建产物里，重新构建并同步 `dist/`，再强制刷新 |

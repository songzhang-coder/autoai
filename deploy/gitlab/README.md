# GitLab plugin server

This directory contains the standalone GitLab deployment used by the plugin market. AutoAI listens directly on port 443, so the GitLab HTTPS endpoint uses port 8444 and SSH uses port 2224. Point `git.example.com` at this host, place `git.example.com.crt` and `git.example.com.key` in `deploy/gitlab/config/ssl/`, then start GitLab.

```bash
docker compose -f deploy/gitlab/docker-compose.yml up -d
```

Create a GitLab administrator token and set `GITLAB_URL=https://git.example.com:8444`, `GITLAB_ADMIN_TOKEN`, `GITLAB_PLUGIN_GROUP=autoai-plugins` and `PLUGIN_MAINTAINERS` in AutoAI's environment. Create the public plugin group in GitLab, then publish each official plugin by pushing its repository `main` (optional local clones under `.plugins/<name>/`).

The plugin center is GitLab with a UI on top. The group `autoai-plugins` is the store and every plugin is its own repository whose `main` is the store version. Each AutoAI user gets their own GitLab account on first use (Maintainer for accounts in `PLUGIN_MAINTAINERS`, Developer otherwise). An installed plugin is a clone under `users/<user>/autoai-plugins/<name>`, and sessions load plugins from those folders. Install runs `git clone`, update runs `git pull`, delete removes the folder, and submitting changes runs `git commit` + `git push -o merge_request.create`. Merging and archiving go through the GitLab API with the user's own token. Repositories with the topic `default` are cloned for every new user.

Back up `config`, `data`, and `logs` together with the PostgreSQL backup. Open ports `8444` and `2224`; users do not need to know or use the SSH port because AutoAI performs all Git operations server-side.

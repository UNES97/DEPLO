package deploy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// detect writes a Dockerfile for a repository that has none. It returns the name of what it
// recognised and the Dockerfile text, or two empty strings.
func detect(root string, port int) (string, string) {
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(root, name))
		return err == nil
	}
	switch {
	case exists("package.json"):
		var pkg struct {
			Scripts map[string]string `json:"scripts"`
		}
		data, err := os.ReadFile(filepath.Join(root, "package.json"))
		if err != nil || json.Unmarshal(data, &pkg) != nil {
			return "", ""
		}
		install, run := "npm install", "npm"
		switch {
		case exists("pnpm-lock.yaml"):
			install, run = "corepack enable && pnpm install --frozen-lockfile", "pnpm"
		case exists("yarn.lock"):
			install, run = "corepack enable && yarn install --frozen-lockfile", "yarn"
		case exists("package-lock.json"):
			install = "npm ci"
		}
		lines := []string{"FROM node:22-alpine", "WORKDIR /app", "COPY . .", "RUN " + install}
		if pkg.Scripts["build"] != "" {
			lines = append(lines, "RUN "+run+" run build")
		}
		start := run + " start"
		if pkg.Scripts["start"] == "" {
			start = "node index.js"
		}
		return "Node.js", strings.Join(append(lines, "ENV NODE_ENV=production HOST=0.0.0.0", "CMD "+start), "\n") + "\n"

	case exists("requirements.txt"):
		start := "python main.py"
		switch {
		case exists("manage.py"):
			start = "python manage.py runserver 0.0.0.0:$PORT"
		case exists("app.py"):
			start = "python app.py"
		}
		return "Python", "FROM python:3.13-slim\nWORKDIR /app\nCOPY . .\nRUN pip install --no-cache-dir -r requirements.txt\nENV PYTHONUNBUFFERED=1\nCMD " + start + "\n"

	case exists("go.mod"):
		return "Go", "FROM golang:alpine AS build\nWORKDIR /src\nCOPY . .\nRUN CGO_ENABLED=0 go build -o /app .\n" +
			"FROM alpine\nRUN apk add --no-cache ca-certificates\nCOPY --from=build /app /app\nCMD [\"/app\"]\n"

	case exists("index.html"):
		return "a static site", "FROM nginx:alpine\nCOPY . /usr/share/nginx/html\n" +
			"RUN mkdir -p /etc/nginx/templates && printf 'server { listen ${PORT}; root /usr/share/nginx/html; location / { try_files $uri $uri/ /index.html; } }\\n' > /etc/nginx/templates/default.conf.template\n"
	}
	return "", ""
}

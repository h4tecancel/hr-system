FROM nginx:1.28-alpine
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY index.html /srv/hr-frontend/index.html
COPY static/ /srv/hr-frontend/static/
EXPOSE 8080

# iot-metrics-simulator

Сервис на Go для обработки потоковых данных (симуляция метрик от API-запросов). Принимает замеры CPU, частоты запросов,
задержки и памяти, вычисляет скользящее среднее и выявляет аномалии с помощью z-score.

## Стек

- Go 1.27.4 для сборки сервиса
- Redis 8.6
- NGINX Ingress Controller 5.8.2
- Helm 3.22.1
- Kubernetes 1.37.0 и Minikube 1.39.0 с драйвером Docker
- Prometheus 3.16.0 и Grafana 13.3.2 для мониторинга
- Docker Engine 29.10.1 и Docker Compose 5.8.1
- Locust 2.47.0 для нагрузочного тестирования

## Контракт

[OpenAPI](openapi.yaml) описывает четыре входящих маршрута для CPU, RPS,
задержки и памяти. Для передачи в Prometheus метрик после обработки
предусмотрен служебный маршрут `GET /metrics`.

При запуске сервер загружает `openapi.yaml` для валидации входящих данных. Для локального запуска необходимо выполнить
`go run ./cmd/api` из корня проекта.

## Логика работы основных функций

Метрики, поступившие от симулятора (Locust), сохраняются в Redis.
Далее горутина расчета читает замеры по порядку приема для каждой метрики и вычисляет скользящее среднее и z-score по
предыдущим 50 замерам. Пока окно заполняется, сохраняется только исходное значение.
При `abs(z-score) > 2` аномалия записывается в журнал. Обычные результаты
расчета видны при `LOG_LEVEL=debug`.

Вторая горутина готовит точки для графика и складывает их в очередь Redis.
`GET /metrics` отдает пачку OpenMetrics для вывода на дашборд.

Если время точки для графика совпало с предыдущим
или оказалось раньше, следующая точка получает время на 1 мс позже
предыдущей.

Задание опроса описано в [ScrapeConfig](deploy/prometheus-scrape.yaml).
Prometheus опрашивает `/metrics` каждые 5 секунд и использует время каждой
точки из пачки OpenMetrics.

При нескольких копиях Go-сервиса опрашивается один общий адрес сервиса.
Очередь и счетчики общие для всех копий. То есть при синтетической нагрузке будет увеличиваться
число копий только сервиса, где выполняется обработка метрик.

![Архитектура](docs/architecture.svg)

## Сборка и запуск Go-сервиса в Minikube

Для запуска нужны Docker и Minikube, для установки NGINX требуется Helm,
для запуска Locust требуется Docker Compose. Все команды выполнять из корня проекта.

1. Запустить Minikube с драйвером Docker:

   ```sh
   minikube start -p minikube --driver=docker
   ```

2. Включить Metrics Server, чтобы HPA получал данные о загрузке CPU:

   ```sh
   minikube addons enable metrics-server
   ```

3. Собрать Docker-образ Go-сервиса:

   ```sh
   docker build -t iot-metrics-simulator:local .
   ```

4. Скачать образ Redis:

   ```sh
   docker pull redis:8.6-alpine
   ```

5. Загрузить образ Go-сервиса в Minikube:

   ```sh
   minikube image load iot-metrics-simulator:local
   ```

6. Загрузить образ Redis в Minikube:

   ```sh
   minikube image load redis:8.6-alpine
   ```

7. Развернуть Go-сервис, Redis и HPA в пространстве имен `iot`:

   ```sh
   minikube kubectl -- apply -f deploy/minikube.yaml
   ```

8. Дождаться, пока HPA получит метрики CPU:

   ```sh
   minikube kubectl -- -n iot wait --for=condition=ScalingActive hpa/iot-api --timeout=90s
   ```

9. Проверить состояние развертывания:

   ```sh
   minikube kubectl -- -n iot get deployment,pods,svc,hpa
   ```

При запуске без нагрузки ожидаются две готовые копии Go-сервиса и одна
копия Redis. HPA поддерживает от 2 до 5 копий Go-сервиса с целевой средней загрузкой CPU 70%
от запроса `100m` на реплику.

## Доступ к API через NGINX

Locust работает в Docker-сети `minikube`. Он отправляет запросы на HTTP-порт
NodePort контроллера NGINX. [Ingress](deploy/ingress.yaml) задает хост
`minikube` и четыре точных пути к сервису `iot-api` на порту `8080`.

1. Проверить контекст Helm и наличие контроллера. Текущий контекст должен быть
   `minikube`. Если класс `nginx` уже обслуживает `nginx.org/ingress-controller`
   и релиз существует, перейти к шагу 3.

   ```sh
   minikube kubectl -- config current-context
   helm list -A --all
   minikube kubectl -- get ingressclass
   ```

2. Установить контроллер в чистом кластере.

   ```sh
   helm install nginx-ingress oci://ghcr.io/nginx/charts/nginx-ingress --version 2.9.2 --namespace nginx-ingress --create-namespace
   ```

3. Дождаться готовности контроллера и проверить порты.

   ```sh
   minikube kubectl -- -n nginx-ingress rollout status deployment/nginx-ingress-controller --timeout=180s
   minikube kubectl -- -n nginx-ingress get svc nginx-ingress-controller
   ```

4. Применить правила и проверить событие `AddedOrUpdated`, класс `nginx`
   и адреса готовых реплик для всех четырех путей.

   ```sh
   minikube kubectl -- apply -f deploy/ingress.yaml
   minikube kubectl -- -n iot describe ingress iot-api-ingress
   ```

   Контроллер применяет правила асинхронно. Если в разделе `Events` еще нет
   события `AddedOrUpdated`, через несколько секунд повторить только команду `describe`.

## Мониторинг

Инструкция предполагает, что в пространстве имен `monitoring` уже установлен
Helm-релиз `prometheus` пакета `kube-prometheus-stack` с Prometheus Operator,
Prometheus и Grafana. Для настройки опроса нужен ресурс `ScrapeConfig`.

1. Настроить опрос сервиса и загрузить дашборд.

   ```sh
   minikube kubectl -- apply -f deploy/prometheus-scrape.yaml
   minikube kubectl -- apply -k deploy/grafana
   ```

2. Запустить перенаправление порта в отдельном терминале и оставить его открытым.

   ```sh
   minikube kubectl -- -n monitoring port-forward svc/prometheus-grafana 3000:80
   ```

3. Открыть [Grafana](http://127.0.0.1:3000). Если открылась форма входа,
   получить имя пользователя и пароль из секрета Kubernetes в отдельном терминале и войти в Grafana.
   Команды выводят учетные данные в открытом виде.

   ```sh
   minikube kubectl -- -n monitoring get secret prometheus-grafana -o go-template='{{index .data "admin-user" | base64decode}}{{"\n"}}'
   minikube kubectl -- -n monitoring get secret prometheus-grafana -o go-template='{{index .data "admin-password" | base64decode}}{{"\n"}}'
   ```

4. Выбрать дашборд **IoT Metrics Simulator**.
   Панель «HTTP-запросы в секунду» показывает фактическую нагрузку на API.
   Панель «Входной RPS» показывает значения, которые генерирует симулятор.

## Запуск Locust

1. Получить HTTP-порт контроллера. Kubernetes может назначить другой номер
   при повторной установке. Убедиться, что команда вывела номер порта.

   ```sh
   port=$(minikube kubectl -- -n nginx-ingress get svc nginx-ingress-controller -o jsonpath='{.spec.ports[?(@.name=="http")].nodePort}')
   echo "$port"
   ```

2. Запустить [Locust](deploy/locust/compose.yaml) в том же терминале.
   Переменная `LOCUST_HOST` заменяет адрес по умолчанию `http://minikube:31318`.

   ```sh
   LOCUST_HOST="http://minikube:${port:?}" docker compose -f deploy/locust/compose.yaml up -d
   ```

3. Открыть [Locust](http://127.0.0.1:8089) и сверить поле Host с адресом
   из шага 2. Запустить одного пользователя на 30 секунд со скоростью
   добавления одного пользователя в секунду.

4. Проверить четыре маршрута во вкладке Statistics и ответы `202` в журнале NGINX.

   ```sh
   minikube kubectl -- -n nginx-ingress logs deployment/nginx-ingress-controller --tail=20
   ```

## Проверка нагрузки в 1000 запросов в секунду

[Сценарий Locust](deploy/locust/locustfile.py) задает до четырех запросов
в секунду на пользователя. После каждых 20 запросов клиент обновляет соединение.

1. Запустить наблюдение за числом реплик и загрузкой CPU в отдельном терминале.

   ```sh
   minikube kubectl -- -n iot get hpa iot-api --watch
   ```

2. Задать в Locust 250 пользователей, скорость добавления 25 пользователей
   в секунду и длительность `5m`. Запустить тест и дождаться автоматической
   остановки.

3. Сравнить RPS после разгона с целью `250 × 4 = 1000`. Проверить ошибки
   и задержки в Locust, скорость расчетов и число реплик в Grafana.

[Первоначальный отчет](docs/report.pdf) описывает этап до перехода на Ingress.
[Дополнение](docs/ingress.pdf) показывает настройку Ingress и повторный тест.

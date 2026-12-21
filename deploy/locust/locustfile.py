from datetime import datetime, timezone
from http import HTTPStatus
from itertools import cycle
from random import uniform

from locust import FastHttpUser, constant_throughput, task


METRICS = (
    ("/metrics/cpu", "cpu", 20, 85),
    ("/metrics/rps", "rps", 100, 800),
    ("/metrics/latency", "latency_ms", 15, 150),
    ("/metrics/memory", "memory_percent", 35, 90),
)
REQUESTS_PER_CONNECTION = 20


class MetricsUser(FastHttpUser):
    wait_time = constant_throughput(4)

    def on_start(self):
        self.measurements = cycle(METRICS)
        self.requests_on_connection = 0

    @task
    def send_measurement(self):
        path, field, minimum, maximum = next(self.measurements)
        payload = {
            "timestamp": datetime.now(timezone.utc).isoformat(),
            field: round(uniform(minimum, maximum), 2),
        }
        with self.client.post(
            path, json=payload, allow_redirects=False, catch_response=True
        ) as response:
            if response.status_code not in (0, HTTPStatus.ACCEPTED):
                response.failure(
                    f"Expected HTTP 202, got {response.status_code}"
                )

        self.requests_on_connection += 1
        if self.requests_on_connection == REQUESTS_PER_CONNECTION:
            self.client.client.clientpool.close()
            self.requests_on_connection = 0

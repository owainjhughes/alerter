#!/usr/bin/env bash
set -euo pipefail

KNATIVE_SERVING=knative-v1.22.1
KNATIVE_KOURIER=knative-v1.22.1
KNATIVE_EVENTING=knative-v1.22.2
KNATIVE_KAFKA_BROKER=knative-v1.22.1
STRIMZI=1.4.0
ARGOCD=v3.6.7

OTLP=http://lgtm.observability.svc.cluster.local:4318

echo "==> Knative Serving"
kubectl apply -f https://github.com/knative/serving/releases/download/$KNATIVE_SERVING/serving-crds.yaml
kubectl apply -f https://github.com/knative/serving/releases/download/$KNATIVE_SERVING/serving-core.yaml
kubectl -n knative-serving wait --for=condition=Available deploy --all --timeout=420s

echo "==> Kourier networking"
kubectl apply -f https://github.com/knative-extensions/net-kourier/releases/download/$KNATIVE_KOURIER/kourier.yaml
kubectl -n kourier-system wait --for=condition=Available deploy --all --timeout=300s
kubectl patch configmap/config-network -n knative-serving --type merge \
  -p '{"data":{"ingress-class":"kourier.ingress.networking.knative.dev"}}'

echo "==> Knative Eventing"
kubectl apply -f https://github.com/knative/eventing/releases/download/$KNATIVE_EVENTING/eventing-crds.yaml
kubectl apply -f https://github.com/knative/eventing/releases/download/$KNATIVE_EVENTING/eventing-core.yaml
kubectl -n knative-eventing wait --for=condition=Available deploy --all --timeout=420s

echo "==> Strimzi (Kafka operator)"
kubectl create namespace kafka --dry-run=client -o yaml | kubectl apply -f -
# The release manifest binds its roles to the namespace "myproject".
curl -fsSL https://github.com/strimzi/strimzi-kafka-operator/releases/download/$STRIMZI/strimzi-cluster-operator-$STRIMZI.yaml \
  | sed 's/namespace: myproject/namespace: kafka/' \
  | kubectl apply --server-side -n kafka -f -
kubectl -n kafka wait --for=condition=Available deploy/strimzi-cluster-operator --timeout=300s

echo "==> Kafka cluster"
kubectl wait --for=condition=Established crd/kafkas.kafka.strimzi.io --timeout=120s
kubectl apply -f deploy/k8s/kafka/kafka-cluster.yaml
kubectl -n kafka wait kafka/alerter-kafka --for=condition=Ready --timeout=480s
kubectl apply -f deploy/k8s/tools/kafka-ui.yaml

echo "==> Knative Kafka Broker"
kubectl apply -f https://github.com/knative-extensions/eventing-kafka-broker/releases/download/$KNATIVE_KAFKA_BROKER/eventing-kafka-controller.yaml
kubectl apply -f https://github.com/knative-extensions/eventing-kafka-broker/releases/download/$KNATIVE_KAFKA_BROKER/eventing-kafka-broker.yaml
kubectl patch configmap/kafka-broker-config -n knative-eventing --type merge \
  -p '{"data":{"bootstrap.servers":"alerter-kafka-kafka-bootstrap.kafka:9092","default.topic.replication.factor":"1"}}'
kubectl -n knative-eventing wait --for=condition=Available deploy/kafka-broker-receiver deploy/kafka-controller --timeout=300s
kubectl -n knative-eventing rollout status statefulset/kafka-broker-dispatcher --timeout=300s

echo "==> Observability (Grafana, Prometheus, Tempo, Loki)"
kubectl apply -k deploy/k8s/observability
kubectl -n observability rollout status deploy/lgtm --timeout=420s
kubectl patch configmap/config-observability -n knative-serving --type merge -p "{\"data\":{
  \"metrics-protocol\":\"http/protobuf\",\"metrics-endpoint\":\"$OTLP/v1/metrics\",
  \"request-metrics-protocol\":\"http/protobuf\",\"request-metrics-endpoint\":\"$OTLP/v1/metrics\",
  \"tracing-protocol\":\"http/protobuf\",\"tracing-endpoint\":\"$OTLP/v1/traces\",\"tracing-sampling-rate\":\"1\"}}"
kubectl patch configmap/config-observability -n knative-eventing --type merge -p "{\"data\":{
  \"metrics-protocol\":\"http/protobuf\",\"metrics-endpoint\":\"$OTLP/v1/metrics\",
  \"tracing-protocol\":\"http/protobuf\",\"tracing-endpoint\":\"$OTLP/v1/traces\",\"tracing-sampling-rate\":\"1\"}}"

echo "==> ArgoCD"
kubectl create namespace argocd --dry-run=client -o yaml | kubectl apply -f -
kubectl apply --server-side -n argocd -f https://raw.githubusercontent.com/argoproj/argo-cd/$ARGOCD/manifests/install.yaml
kubectl -n argocd wait --for=condition=Available deploy --all --timeout=420s
kubectl apply -f argocd/application.yaml

echo "Platform ready. ArgoCD is now deploying the alerter chart from main."

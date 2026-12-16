{{/*
Common labels
*/}}
{{- define "common.labels" -}}
app.kubernetes.io/name: {{ include "common.name" . }}
helm.sh/chart: {{ include "common.chart" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Name of the common
*/}}
{{- define "common.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end }}

{{/*
Chart name
*/}}
{{- define "common.chart" -}}
{{- .Chart.Name }}-{{ .Chart.Version | replace "+" "_" }}
{{- end }}

{{/*
Full name of the common
*/}}
{{- define "common.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride -}}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/*
PVC name
*/}}
{{- define "common.pvc.name" -}}
{{- printf "%s-pvc" (include "common.name" .) }}
{{- end }}

{{/*
PV name
*/}}
{{- define "common.pv.name" -}}
{{- printf "%s-%s-pv" .Release.Namespace (include "common.name" .) }}
{{- end }}

{{/*
Deployment name
*/}}
{{- define "common.deployment.name" -}}
{{- printf "%s" (include "common.name" .) }}
{{- end }}

{{/*
Service name
*/}}
{{- define "common.service.name" -}}
{{- printf "%s" (include "common.name" .) }}
{{- end }}

{{/*
Ingress name
*/}}
{{- define "common.ingress.name" -}}
{{- printf "%s" (include "common.name" .) }}
{{- end }}

{{/*
globalConfigmap name
*/}}
{{- define "common.globalConfigmap.name" -}}
{{- printf "%s-global-env" (include "common.name" .) }}
{{- end }}

{{/*
Selector labels
*/}}
{{- define "common.selectorLabels" -}}
app.kubernetes.io/name: {{ include "common.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
容器环境变量及 Secret/ConfigMap 来源
*/}}
{{- define "common.containerEnvironment" -}}
env:
  {{- range .Values.environment }}
  - name: {{ .name | quote }}
    {{- if hasKey . "value" }}
    value: {{ .value | quote }}
    {{- end }}
    {{- if hasKey . "valueFrom" }}
    valueFrom:
      {{- toYaml .valueFrom | nindent 6 }}
    {{- end }}
  {{- end }}
envFrom:
  - prefix: NJHF_
    configMapRef:
      name: {{ include "common.globalConfigmap.name" . }}
  {{- with .Values.envFrom }}
  {{- toYaml . | nindent 2 }}
  {{- end }}
{{- end }}

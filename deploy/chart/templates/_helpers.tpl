{{- define "mouseion.fullname" -}}
{{- .Release.Name -}}
{{- end -}}

{{- define "mouseion.nlpServiceName" -}}
{{- include "mouseion.fullname" . -}}-nlp
{{- end -}}

{{- define "mouseion.nlpLabels" -}}
app.kubernetes.io/name: mouseion
app.kubernetes.io/instance: {{ .Release.Name | quote }}
app.kubernetes.io/component: nlp
{{- end -}}

{{- define "mouseion.webLabels" -}}
app.kubernetes.io/name: mouseion
app.kubernetes.io/instance: {{ .Release.Name | quote }}
app.kubernetes.io/component: web
{{- end -}}

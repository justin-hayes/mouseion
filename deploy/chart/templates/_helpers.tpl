{{- define "mouseion.fullname" -}}
{{- .Release.Name -}}
{{- end -}}

{{- define "mouseion.nlpLabels" -}}
app.kubernetes.io/name: mouseion
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: nlp
{{- end -}}

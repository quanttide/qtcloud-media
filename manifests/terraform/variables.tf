variable "region" {
  description = "阿里云地域"
  type        = string
  default     = "cn-hangzhou"
}

variable "project" {
  description = "项目名（资源命名前缀）"
  type        = string
  default     = "qtcloud-media"
}

variable "environment" {
  description = "环境：dev / prod"
  type        = string
  default     = "prod"
}

variable "oss_bucket_name" {
  description = "Studio 静态站点桶名（OSS 全局唯一；可覆盖，默认 {repo}-studio）"
  type        = string
  default     = "qtcloud-media-studio"
}

variable "provider_bucket_name" {
  description = "provider 数据桶名（命名表：{应用}-provider，私有）"
  type        = string
  default     = "qtcloud-media-provider"
}

variable "image" {
  description = "provider FC 容器镜像（ACR 地址）。由 CI 注入"
  type        = string
  default     = ""
}

variable "oss_access_key_id" {
  description = "provider 数据桶凭证（注入函数环境变量 QTCLOUD_OSS_ACCESS_KEY_ID；明文落 tfstate，后续换 FC 角色注入）"
  type        = string
  default     = ""
  sensitive   = true
}

variable "oss_access_key_secret" {
  description = "provider 数据桶凭证（注入函数环境变量 QTCLOUD_OSS_ACCESS_KEY_SECRET；明文落 tfstate，后续换 FC 角色注入）"
  type        = string
  default     = ""
  sensitive   = true
}

variable "fc_memory" {
  description = "provider 函数内存（MB）"
  type        = number
  default     = 512
}

variable "fc_timeout" {
  description = "provider 函数超时（秒）"
  type        = number
  default     = 60
}

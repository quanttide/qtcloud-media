# ============================================================
# provider（量潮媒体云数据面）—— 阿里云 FC 3.0 容器部署
#
# 持久化全在 OSS 数据桶（provider-bucket.tf）：QTCLOUD_MEDIA_STORE_DRIVER=oss，
# 凭证由 CI 经 TF_VAR_oss_* 注入环境变量（明文落 tfstate，后续换角色注入）。
# 本地开发不走 FC：file 驱动 + 各 scope 的 data/。
# 镜像由 release-provider 流水线推 ACR 后注入 var.image。
# ============================================================

# FC 默认角色：允许 FC 服务挂载弹性网卡访问 VPC（应用级）
resource "alicloud_ram_role" "fc" {
  role_name = "${local.app_name_prefix}-fc"
  assume_role_policy_document = jsonencode({
    Statement = [{
      Action    = "sts:AssumeRole"
      Effect    = "Allow"
      Principal = { Service = ["fc.aliyuncs.com"] }
    }]
    Version = "1"
  })
  description = "Function Compute 默认角色（qtcloud-media）"
}

resource "alicloud_ram_role_policy_attachment" "fc_vpc" {
  policy_name = "AliyunECSNetworkInterfaceManagementAccess"
  policy_type = "System"
  role_name   = alicloud_ram_role.fc.role_name
}

resource "alicloud_fcv3_function" "provider" {
  function_name   = local.app_name_prefix
  description     = "量潮媒体云数据面（render / publish / 账号 / 主题，四动词薄服务）"
  runtime         = "custom-container"
  handler         = "index.handler"
  cpu             = 0.5
  memory_size     = var.fc_memory
  disk_size       = 512
  timeout         = var.fc_timeout
  internet_access = true
  role            = alicloud_ram_role.fc.arn

  custom_container_config {
    image = var.image
    port  = 8787
  }

  environment_variables = {
    # 监听必须放开回环：容器里 127.0.0.1 只有自己能访问
    QTCLOUD_MEDIA_ADDR = "0.0.0.0:8787"
    # 持久化：oss 驱动 + 数据桶（provider-bucket.tf）
    QTCLOUD_MEDIA_STORE_DRIVER = "oss"
    QTCLOUD_MEDIA_STORE_PATH   = alicloud_oss_bucket.provider.bucket
    QTCLOUD_OSS_ENDPOINT       = "https://oss-${var.region}.aliyuncs.com"
    # 凭证经 TF_VAR_oss_* 注入——明文落 tfstate，后续换 FC 角色注入
    QTCLOUD_OSS_ACCESS_KEY_ID     = var.oss_access_key_id
    QTCLOUD_OSS_ACCESS_KEY_SECRET = var.oss_access_key_secret
    # 容器里日志用 json
    QTCLOUD_MEDIA_LOG_FORMAT = "json"
  }

  tags = {
    project     = var.project
    environment = var.environment
  }
}

resource "alicloud_fcv3_trigger" "http" {
  function_name = alicloud_fcv3_function.provider.function_name
  trigger_name  = "http"
  trigger_type  = "http"
  qualifier     = "LATEST"
  trigger_config = jsonencode({
    authType = "anonymous"
    methods  = ["GET", "POST", "PUT", "DELETE", "HEAD", "OPTIONS"]
  })
}

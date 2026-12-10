# =============================================================================
# provider 数据桶（qtcloud-media-provider）——账号与发布记录的持久介质
#
# 为什么必须有：FC 容器只有 /tmp 可写、实例回收即失，业务数据不能留在容器里。
# 生产驱动 oss（QTCLOUD_MEDIA_STORE_DRIVER=oss，桶名即 QTCLOUD_MEDIA_STORE_PATH，
# 见 src/provider/src/store.rs）；本地开发走 file 驱动落各 scope 的 data/（已 gitignore）。
#
# 凭证注入：CI 用 TF_VAR_oss_access_key_id/secret 写进函数环境变量
# QTCLOUD_OSS_ACCESS_KEY_ID/SECRET（见 provider-fc.tf）——明文落 tfstate，
# 后续换 FC 角色注入后删除这两个变量。
# =============================================================================

resource "alicloud_oss_bucket" "provider" {
  bucket            = var.provider_bucket_name
  storage_class     = "Standard"
  resource_group_id = data.terraform_remote_state.platform.outputs.resource_group_id

  tags = {
    project     = var.project
    environment = var.environment
  }

  # 版本控制：误删/误写可回滚；记录只增，版本量增长很小
  versioning {
    status = "Enabled"
  }

  # SSE-OSS：OSS 托管密钥、自动轮换、免费。账号含 app_secret，兜底一层
  server_side_encryption_rule {
    sse_algorithm = "AES256"
  }
}

# 阻止公共访问：数据桶不对公网开放
resource "alicloud_oss_bucket_public_access_block" "provider" {
  bucket              = alicloud_oss_bucket.provider.bucket
  block_public_access = true
}

# 三件套之一：显式私有
resource "alicloud_oss_bucket_acl" "provider" {
  bucket = alicloud_oss_bucket.provider.bucket
  acl    = "private"
}

# FC 角色最小权限：只读写本桶（ListObjects 要求桶级资源，其余给到对象级）
resource "alicloud_ram_policy" "fc_oss" {
  policy_name = "${local.app_name_prefix}-oss-provider"
  description = "qtcloud-media provider 数据桶最小读写权限"

  policy_document = jsonencode({
    Version = "1"
    Statement = [
      {
        Effect = "Allow"
        Action = [
          "oss:GetObject",
          "oss:PutObject",
          "oss:DeleteObject",
          "oss:ListObjects",
          "oss:ListObjectVersions"
        ]
        Resource = [
          "acs:oss:*:*:${alicloud_oss_bucket.provider.bucket}",
          "acs:oss:*:*:${alicloud_oss_bucket.provider.bucket}/*"
        ]
      }
    ]
  })
}

resource "alicloud_ram_role_policy_attachment" "fc_oss" {
  policy_name = alicloud_ram_policy.fc_oss.policy_name
  policy_type = "Custom"
  role_name   = alicloud_ram_role.fc.role_name
}

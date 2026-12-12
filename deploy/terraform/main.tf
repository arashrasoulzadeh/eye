terraform {
  required_version = ">= 1.5.0"

  required_providers {
    kubernetes = {
      source  = "hashicorp/kubernetes"
      version = "~> 2.0"
    }
    helm = {
      source  = "hashicorp/helm"
      version = "~> 2.0"
    }
  }
}

variable "namespace" {
  type    = string
  default = "eye"
}

variable "admin_key" {
  type      = string
  sensitive = true
  default   = ""
  nullable  = false
}

variable "api_key_salt" {
  type      = string
  sensitive = true
  default   = ""
  nullable  = false
}

variable "database_url" {
  type      = string
  sensitive = true
  default   = ""
}

variable "existing_auth_secret" {
  description = "Existing same-namespace Secret containing ADMIN_KEY and API_KEY_SALT."
  type        = string
  default     = ""
  nullable    = false
}

variable "existing_database_secret" {
  description = "Existing same-namespace Secret containing DATABASE_URL and, for multiple replicas, INGEST_DATABASE_URL."
  type        = string
  default     = ""
  nullable    = false
}

variable "database_migration_mode" {
  type     = string
  default  = "startup"
  nullable = false

  validation {
    condition     = contains(["startup", "external"], var.database_migration_mode)
    error_message = "Use startup or external; run migration-only separately."
  }
}

variable "enable_postgres_rls" {
  type     = bool
  default  = false
  nullable = false
}

variable "server_replicas" {
  type     = number
  default  = 1
  nullable = false

  validation {
    condition     = var.server_replicas >= 1 && floor(var.server_replicas) == var.server_replicas
    error_message = "Server replicas must be a positive integer."
  }
}

variable "pii_fields" {
  description = "Comma-separated event fields to redact."
  type        = string
  default     = ""
  nullable    = false
}

variable "pii_detection" {
  description = "Enable automatic PII detection."
  type        = bool
  default     = false
  nullable    = false
}

variable "session_disable_ip" {
  description = "Disable session IP and IP-derived location."
  type        = bool
  default     = false
  nullable    = false
}

variable "session_disable_user_agent" {
  description = "Disable session user-agent collection."
  type        = bool
  default     = false
  nullable    = false
}

variable "session_disable_device_info" {
  description = "Disable session device metadata."
  type        = bool
  default     = false
  nullable    = false
}

variable "ingress_require_tls" {
  type     = bool
  default  = false
  nullable = false
}

variable "ingress_tls_secret_name" {
  description = "Existing same-namespace TLS Secret covering the admin and API hostnames."
  type        = string
  default     = ""
  nullable    = false
}

variable "chart_path" {
  type    = string
  default = "../helm/eye"
}

variable "admin_host" {
  type    = string
  default = "eye.example.com"
}

variable "api_host" {
  type    = string
  default = "eye-api.example.com"
}

variable "managed_postgres" {
  type    = bool
  default = false
}

variable "managed_redis" {
  type    = bool
  default = false
}

variable "postgres_password" {
  type      = string
  sensitive = true
  default   = ""
}

resource "kubernetes_namespace" "eye" {
  metadata {
    name = var.namespace
  }
}

resource "helm_release" "eye" {
  name      = "eye"
  namespace = kubernetes_namespace.eye.metadata[0].name
  chart     = var.chart_path

  values = [yamlencode({
    server = {
      adminKey                 = var.admin_key
      apiKeySalt               = var.api_key_salt
      existingAuthSecret       = var.existing_auth_secret
      databaseURL              = var.database_url
      existingDatabaseSecret   = var.existing_database_secret
      databaseMigrationMode    = var.database_migration_mode
      enablePostgresRLS        = var.enable_postgres_rls
      replicas                 = var.server_replicas
      piiFields                = var.pii_fields
      piiDetection             = var.pii_detection
      sessionDisableIP         = var.session_disable_ip
      sessionDisableUserAgent  = var.session_disable_user_agent
      sessionDisableDeviceInfo = var.session_disable_device_info
    }
    dependencies = {
      postgres = {
        enabled  = var.managed_postgres
        password = var.postgres_password
      }
      redis = {
        enabled = var.managed_redis
      }
    }
    ingress = {
      enabled       = true
      adminHost     = var.admin_host
      apiHost       = var.api_host
      requireTLS    = var.ingress_require_tls
      tlsSecretName = var.ingress_tls_secret_name
    }
  })]

  lifecycle {
    precondition {
      condition     = var.existing_auth_secret != "" ? (var.admin_key == "" && var.api_key_salt == "") : (trimspace(var.admin_key) != "" && trimspace(var.api_key_salt) != "")
      error_message = "Provide an existing auth Secret or both inline authentication values, not both."
    }

    precondition {
      condition     = var.existing_database_secret == "" || (var.database_url == "" && !var.managed_postgres)
      error_message = "An existing database Secret cannot be combined with an inline database URL or bundled PostgreSQL."
    }

    precondition {
      condition     = var.database_migration_mode != "external" || var.database_url != "" || var.existing_database_secret != "" || var.managed_postgres
      error_message = "External migration mode requires PostgreSQL."
    }

    precondition {
      condition     = var.server_replicas == 1 || (var.existing_database_secret != "" && var.database_migration_mode == "external" && var.enable_postgres_rls && !var.managed_postgres)
      error_message = "Multiple replicas require an existing external database Secret, external migrations, and enabled RLS."
    }

    precondition {
      condition     = !var.ingress_require_tls || trimspace(var.ingress_tls_secret_name) != ""
      error_message = "TLS-required ingress needs an existing TLS Secret name."
    }
  }
}

# Terraform >= 1.7: mock providers keep all plans offline.
mock_provider "kubernetes" {}
mock_provider "helm" {}

run "existing_secrets_and_ha_values" {
  command = plan

  variables {
    existing_auth_secret     = "staging-auth"
    existing_database_secret = "staging-db"
    database_migration_mode  = "external"
    enable_postgres_rls      = true
    server_replicas          = 2
    ingress_require_tls      = true
    ingress_tls_secret_name  = "staging-tls"
  }

  assert {
    condition = (
      yamldecode(helm_release.eye.values[0]).server.existingAuthSecret == "staging-auth" &&
      yamldecode(helm_release.eye.values[0]).server.existingDatabaseSecret == "staging-db" &&
      yamldecode(helm_release.eye.values[0]).server.databaseMigrationMode == "external" &&
      yamldecode(helm_release.eye.values[0]).server.enablePostgresRLS &&
      yamldecode(helm_release.eye.values[0]).server.replicas == 2 &&
      yamldecode(helm_release.eye.values[0]).server.adminKey == "" &&
      yamldecode(helm_release.eye.values[0]).server.apiKeySalt == "" &&
      yamldecode(helm_release.eye.values[0]).server.databaseURL == "" &&
      yamldecode(helm_release.eye.values[0]).ingress.requireTLS &&
      yamldecode(helm_release.eye.values[0]).ingress.tlsSecretName == "staging-tls"
    )
    error_message = "Existing Secret references and HA/TLS settings must reach the Helm release without inline credentials."
  }
}

run "legacy_inline_defaults" {
  command = plan

  variables {
    admin_key    = "synthetic-admin-fixture"
    api_key_salt = "synthetic-salt-fixture"
  }

  assert {
    condition = (
      yamldecode(helm_release.eye.values[0]).server.replicas == 1 &&
      yamldecode(helm_release.eye.values[0]).server.databaseMigrationMode == "startup" &&
      !yamldecode(helm_release.eye.values[0]).server.enablePostgresRLS &&
      !yamldecode(helm_release.eye.values[0]).ingress.requireTLS &&
      yamldecode(helm_release.eye.values[0]).server.existingAuthSecret == "" &&
      yamldecode(helm_release.eye.values[0]).server.existingDatabaseSecret == "" &&
      yamldecode(helm_release.eye.values[0]).server.adminKey == "synthetic-admin-fixture"
    )
    error_message = "Legacy single-replica configuration and defaults must remain compatible."
  }
}

run "reject_missing_auth" {
  command = plan

  expect_failures = [helm_release.eye]
}

run "reject_mixed_auth" {
  command = plan

  variables {
    existing_auth_secret = "staging-auth"
    admin_key            = "synthetic-admin-fixture"
  }

  expect_failures = [helm_release.eye]
}

run "reject_mixed_database" {
  command = plan

  variables {
    existing_auth_secret     = "staging-auth"
    existing_database_secret = "staging-db"
    managed_postgres         = true
  }

  expect_failures = [helm_release.eye]
}

run "reject_unsafe_replicas" {
  command = plan

  variables {
    existing_auth_secret     = "staging-auth"
    existing_database_secret = "staging-db"
    server_replicas          = 2
  }

  expect_failures = [helm_release.eye]
}

run "reject_missing_tls" {
  command = plan

  variables {
    existing_auth_secret = "staging-auth"
    ingress_require_tls  = true
  }

  expect_failures = [helm_release.eye]
}

run "privacy_controls_forwarded" {
  command = plan

  variables {
    existing_auth_secret        = "staging-auth"
    pii_fields                  = "user_id,email"
    pii_detection               = true
    session_disable_ip          = true
    session_disable_user_agent  = true
    session_disable_device_info = true
  }

  assert {
    condition = (
      yamldecode(helm_release.eye.values[0]).server.piiFields == "user_id,email" &&
      yamldecode(helm_release.eye.values[0]).server.piiDetection &&
      yamldecode(helm_release.eye.values[0]).server.sessionDisableIP &&
      yamldecode(helm_release.eye.values[0]).server.sessionDisableUserAgent &&
      yamldecode(helm_release.eye.values[0]).server.sessionDisableDeviceInfo
    )
    error_message = "All existing Helm privacy controls must be configurable through Terraform."
  }
}

run "privacy_defaults_unchanged" {
  command = plan

  variables {
    existing_auth_secret = "staging-auth"
  }

  assert {
    condition = (
      yamldecode(helm_release.eye.values[0]).server.piiFields == "" &&
      !yamldecode(helm_release.eye.values[0]).server.piiDetection &&
      !yamldecode(helm_release.eye.values[0]).server.sessionDisableIP &&
      !yamldecode(helm_release.eye.values[0]).server.sessionDisableUserAgent &&
      !yamldecode(helm_release.eye.values[0]).server.sessionDisableDeviceInfo
    )
    error_message = "Existing deployments must keep their current privacy defaults until explicitly configured."
  }
}

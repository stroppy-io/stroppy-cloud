# Ranger's own files: the image's install.properties with the database on
# this machine and no audit store, and the script that makes a product's service.
install = """PYTHON_COMMAND_INVOKER=python3
RANGER_ADMIN_LOG_DIR=/var/log/ranger
RANGER_PID_DIR_PATH=/var/run/ranger
DB_FLAVOR=POSTGRES
SQL_CONNECTOR_JAR=/usr/share/java/postgresql.jar
RANGER_ADMIN_LOGBACK_CONF_FILE=/opt/ranger/admin/ews/webapp/WEB-INF/classes/conf/logback.xml
db_root_user=postgres
db_host=127.0.0.1
db_name=ranger
postgres_core_file=db/postgres/optimized/current/ranger_core_db_postgres.sql
postgres_audit_file=db/postgres/xa_audit_db_postgres.sql
mysql_core_file=db/mysql/optimized/current/ranger_core_db_mysql.sql
mysql_audit_file=db/mysql/xa_audit_db.sql
audit_store=
audit_solr_urls=
audit_solr_collection_name=ranger_audits
audit_elasticsearch_urls=
audit_elasticsearch_port=9200
audit_elasticsearch_protocol=http
audit_elasticsearch_user=elastic
audit_elasticsearch_password=elasticsearch
audit_elasticsearch_index=ranger_audits
audit_elasticsearch_bootstrap_enabled=true
policymgr_external_url=http://127.0.0.1:6080
policymgr_http_enabled=true
unix_user=ranger
unix_user_pwd=ranger
unix_group=ranger
oracle_core_file=
sqlserver_core_file=
sqlanywhere_core_file=
cred_keystore_filename=
XAPOLICYMGR_DIR=$PWD
app_home=$PWD/ews/webapp
TMPFILE=$PWD/.fi_tmp
LOGFILE=$PWD/logfile
LOGFILES=\"$LOGFILE\"
JAVA_BIN='java'
JAVA_VERSION_REQUIRED='1.8'
ranger_admin_max_heap_size=1g
PATCH_RETRY_INTERVAL=120
STALE_PATCH_ENTRY_HOLD_TIME=10
hadoop_conf=
authentication_method=UNIX
spnego_principal=
spnego_keytab=
token_valid=
admin_principal=
admin_keytab=
lookup_principal=
lookup_keytab=
audit_jaas_client_loginModuleName=
audit_jaas_client_loginModuleControlFlag=
audit_jaas_client_option_useKeyTab=
audit_jaas_client_option_storeKey=
audit_jaas_client_option_useTicketCache=
audit_jaas_client_option_serviceName=
audit_jaas_client_option_keyTab=
audit_jaas_client_option_principal=
"""
# The name of the policy that lets the user do everything.
everything = "everything"
services = """# The service a product downloads its policies from, and the policy that lets
# its user do everything. Ranger makes such policies itself only for resources
# with every level mandatory, and a product may have none of those: Polaris.
import time
from apache_ranger.client.ranger_client import RangerClient
from apache_ranger.model.ranger_policy import RangerPolicy
from apache_ranger.model.ranger_service import RangerService

name, kind, user, everything = %s
client = RangerClient("http://127.0.0.1:6080", ("admin", "rangerR0cks!"))
for _ in range(60):
    try:
        client.find_services()
        break
    except Exception:
        time.sleep(5)
if client.get_service(name) is None:
    client.create_service(RangerService({"name": name, "type": kind, "configs": {"username": user, "password": user}}))
if client.get_policy(name, everything) is None:
    definition = client.get_service_def(kind)
    parents = {r["name"]: r.get("parent") for r in definition.resources}

    def path(level):
        return dict(path(parents[level]) if parents[level] else {}, **{level: {"values": ["*"]}})

    paths = [path(level) for level in parents]
    client.create_policy(RangerPolicy({
        "service": name, "name": everything, "resources": paths[0], "additionalResources": paths[1:],
        "policyItems": [{"users": [user], "accesses": [{"type": a["name"], "isAllowed": True} for a in definition.accessTypes]}],
    }))
print("services", [s.name for s in client.find_services()])
"""

# Prueba DNS de Field

**Comando:** `soptraz dns-test`  
**Estado:** integrada en `main` por PR #133. Ejecuta consultas DNS explícitas al resolver configurado; no modifica DNS ni garantiza un único paquete de red.  
**Modo:** prueba activa, solo lectura de configuración.

## Uso

~~~sh
# Consultar el nombre usando el resolver configurado en el sistema
go run ./cmd/soptraz dns-test --name example.com

# Probar un nombre de la red local
go run ./cmd/soptraz dns-test --name impresora.local --timeout 5s

# Obtener un resultado estructurado
go run ./cmd/soptraz dns-test --name example.com --json
~~~

## Comportamiento

- Exige un único nombre de host indicado expresamente por el técnico.
- Utiliza el resolver configurado en el sistema operativo; no fija un DNS público ni sustituye la configuración local.
- Devuelve direcciones IPv4/IPv6, tiempo de resolución, estado y código de error estable.
- Acepta nombres locales de una etiqueta y nombres terminados en punto. Los nombres internacionalizados deben proporcionarse en formato IDNA ASCII (punycode).
- Limita a ocho las direcciones mostradas y el timeout a 500 ms–10 s (3 s por defecto).
- Devuelve errores normalizados, declara `mutations_applied=false`; no incluye el texto de error nativo del resolver ni lee/expone la lista de servidores DNS.

## Límites y privacidad

- Es una consulta activa: el resolver del sistema puede emitir varias consultas A/AAAA, usar dominios de búsqueda o aplicar reintentos propios. SOPTRAZ realiza una única operación lógica de lookup y no afirma que sea un único paquete DNS.
- No hace barridos, no consulta nombres por iniciativa propia y no realiza pruebas TCP.
- No modifica DNS, proxy, firewall, rutas, interfaces ni archivos del sistema.
- El nombre consultado y las direcciones devueltas aparecen en el informe porque forman parte de la prueba. Revisar el resultado antes de compartirlo.
- Un resultado correcto demuestra que el resolver devolvió direcciones en ese momento; no acredita conectividad TCP, TLS ni disponibilidad de la aplicación.

La implementación usa `net.Resolver` del runtime Go y no depende de un binario externo. Las pruebas utilizan un resolver inyectado, por lo que no necesitan Internet ni modifican la configuración del equipo.

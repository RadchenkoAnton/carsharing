"use strict";

window.addEventListener("DOMContentLoaded", function () {
    SwaggerUIBundle({
        url: "/swagger/openapi.json",
        dom_id: "#swagger-ui",
        layout: "BaseLayout",
        presets: [SwaggerUIBundle.presets.apis],
        deepLinking: false,
        docExpansion: "none",
        filter: true,
        defaultModelsExpandDepth: -1,
        supportedSubmitMethods: [],
        tryItOutEnabled: false,
        validatorUrl: null,
        persistAuthorization: false,
        queryConfigEnabled: false
    });
});
